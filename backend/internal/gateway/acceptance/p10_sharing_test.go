package acceptance_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/profile"
)

const sharingMigration = "026_member_sharing.sql"

func TestP10Sharing(t *testing.T) {
	f := newM3Fixture(t)
	app := f.register(t, "sharing")
	admitted := f.admit(t, app, "sharing")
	call := func(action string, in map[string]any, status int) application.MemberPage {
		t.Helper()
		var out application.MemberPage
		appCall(t, f.s, app.AppCredential, "POST", "/members/"+action, in, &out, status)
		return out
	}
	call("start", map[string]any{}, 403)
	policy := map[string]any{"profile_events": true, "history_events": true, "history_org_ids": []string{f.owner.Base.String()}, "history_from": "2020-01-01T00:00:00Z"}
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"sync_employee_number": true, "member_sharing": policy}, 200)
	var regs []application.ApplicationView
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/registrations?registration_id="+app.ID.String(), "", nil, &regs, 200)
	if len(regs) != 1 || regs[0].Sharing == nil || !regs[0].Sharing.Profile || len(regs[0].Sharing.Orgs) != 1 {
		t.Fatal("missing admin policy")
	}
	start := call("start", map[string]any{}, 200)
	in := map[string]any{"stream_epoch": start.Epoch}
	var v profile.View
	requestJSON(t, f.user, f.s.origin, "GET", "/v1/profile", "", nil, &v, 200)
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/management/me/profile", "", map[string]string{"display_name": "New name", "employee_number": "00123", "expected_version": strconv.FormatUint(v.Version, 10)}, nil, 200)
	at := time.Now()
	if page := call("subjects", in, 200); len(page.Subjects) != 1 || page.Subjects[0] != admitted.Subject {
		t.Fatalf("subjects %+v", page)
	}
	if page := call("history", in, 200); len(page.History) == 0 {
		t.Fatal("missing baseline")
	}
	for range 2 {
		page := call("pull", in, 200)
		if len(page.Events) != 1 || page.Events[0].Subject != admitted.Subject || len(page.Events[0].Fields) != 1 || page.Events[0].Fields[0] != "employee_number" {
			t.Fatalf("events %+v", page)
		}
		t.Log("after write response", time.Since(at))
	}
	in["ack_seq"] = "2"
	call("ack", in, 400)
	in["ack_seq"] = "1"
	call("ack", in, 200)
	call("ack", in, 200)
	if len(call("pull", in, 200).Events) != 0 {
		t.Fatal("ack lost")
	}
	tx, err := f.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := memberfeed.Profile(t.Context(), tx, f.owner.ID, []string{"employee_number"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if page := call("pull", in, 200); page.High != 1 {
		t.Fatal("rollback leaked progress")
	}

	staff := consolePerson(t, f, f.owner.Base, "History")
	// A closed relationship overlaps the grant only after 2020.
	change := map[string]any{"acting_org_id": f.owner.Base, "account_id": staff.id, "valid_from": "2018-01-01T00:00:00Z", "valid_until": "2021-01-01T00:00:00Z", "reason": "Verify history clipping"}
	var rel operation.Result
	const path = "/v1/management/memberships/history"
	requestJSON(t, f.user, f.s.origin, "POST", path, "", change, &rel, 200)
	selectID := map[string]any{"stream_epoch": start.Epoch, "membership_id": rel.ID}
	page := call("history", selectID, 200)
	if len(page.History) != 1 || page.History[0].Start.Year() != 2020 || page.History[0].Version != 1 || page.History[0].Person != staff.id {
		t.Fatalf("backfill %+v", page)
	}
	change["membership_id"], change["expected_version"], change["valid_until"] = rel.ID, "1", "2019-01-01T00:00:00Z"
	requestJSON(t, f.user, f.s.origin, "POST", path, "", change, nil, 200)
	if len(call("history", selectID, 200).History) != 0 {
		t.Fatal("out of scope relation")
	}
	page = call("pull", in, 200)
	if len(page.Events) < 2 {
		t.Fatalf("missing history %+v", page)
	}
	for _, e := range page.Events[len(page.Events)-2:] {
		if e.Type != "membership_changed" || e.Membership != rel.ID || e.From.Year() != 2020 || e.Until.Year() != 2021 {
			t.Fatalf("correction %+v", e)
		}
	}
	sqlExec(t, f.s.db, "UPDATE member_feed_event SET created_at=UTC_TIMESTAMP()-INTERVAL 8 DAY WHERE registration_id=?", app.ID[:])
	call("pull", in, 409)
	restart := call("start", map[string]any{}, 200)
	call("pull", in, 409)
	in = map[string]any{"stream_epoch": restart.Epoch}
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"sync_employee_number": false}, 200)
	call("pull", in, 409)
	f.lifecycle(t, app.ID, "", "pause", "3", nil, 200)
	call("start", map[string]any{}, 403)
	f.lifecycle(t, app.ID, "", "resume", "4", nil, 200)
	call("start", map[string]any{}, 200)
	f.lifecycle(t, app.ID, "", "configure", "5", map[string]any{"member_sharing": map[string]any{}}, 200)
	call("history", map[string]any{}, 403)
	if count(t, f.s.db, "SELECT COUNT(*) FROM member_feed_event") != 0 {
		t.Fatal("disabled backlog")
	}
}

func TestP10SharingMigration(t *testing.T) {
	db := databaseAtBaseline(t, sharingMigration)
	base, id, epoch, event := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','Existing','active')", base[:])
	sqlExec(t, db, "INSERT INTO app_registration (id,app_key,name,base_id,state,ttl_seconds) VALUES (?,'previous','Previous',?,'paused',86400)", id[:], base[:])
	sqlExec(t, db, `INSERT INTO outbox_event(event_id,operation_id,registration_id,stream_epoch,seq,event_type,safe_payload,committed_at,next_attempt_at)
 VALUES(?,?,?,?,7,'display_name_changed',JSON_OBJECT('display_name','previous'),UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, event[:], event[:], id[:], epoch[:])
	sqlExec(t, db, `INSERT INTO app_event(registration_id,stream_epoch,seq,event_id,event_type,public_payload,committed_at)
 SELECT registration_id,stream_epoch,seq,event_id,event_type,safe_payload,committed_at FROM outbox_event`)
	for range 2 {
		applyMigration(t, db, sharingMigration)
	}
	if count(t, db, "SELECT baseline_version FROM schema_baseline") != 16 || count(t, db, "SELECT COUNT(*) FROM member_feed") != 0 {
		t.Fatal("unexpected defaults")
	}
	if count(t, db, `SELECT COUNT(*) FROM outbox_event o JOIN app_event a USING(event_id,registration_id,stream_epoch,seq)
 WHERE seq=7 AND o.event_type='watermark' AND a.event_type='watermark' AND o.safe_payload=JSON_OBJECT('scope','registration') AND a.public_payload=o.safe_payload`) != 1 {
		t.Fatal("legacy name migration lost sequence or exposed data")
	}
}

func TestP10SharingAutonomous(t *testing.T) {
	f := newM3Fixture(t)
	const name = "share-auto"
	var app operation.Result
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/management/registrations", "", map[string]any{
		"base_id": f.owner.Base, "app_key": name, "name": name, "client_id": "m3-" + name, "audience": "api-" + name,
		"redirect_uri": f.s.origin + "/callback/" + name, "ttl_seconds": 172800, "mapping_mode": "partial", "session_policy": "autonomous", "reason": "Verify subscription"}, &app, 200)
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"member_sharing": map[string]any{"history_org_ids": []string{f.owner.Base.String()}, "history_from": "2020-01-01T00:00:00Z"}}, 403)
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"member_sharing": map[string]any{"profile_events": true}}, 403)
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"sync_display_name": true, "member_sharing": map[string]any{"profile_events": true}}, 200)
	var start application.MemberPage
	appCall(t, f.s, app.AppCredential, "POST", "/members/start", map[string]any{}, &start, 200)
	in := map[string]any{"stream_epoch": start.Epoch}
	appCall(t, f.s, app.AppCredential, "POST", "/members/history", in, nil, 403)
	requestAdmission(t, f.s.origin, "/v2/application/admissions", app.AppCredential, map[string]string{"session_policy": "autonomous", "access_token": f.applicationToken(t, app, name)}, nil, 200)
	var page application.MemberPage
	appCall(t, f.s, app.AppCredential, "POST", "/members/pull", in, &page, 200)
	if len(page.Events) != 1 || page.Events[0].Type != "profile_refresh" {
		t.Fatalf("first admission %+v", page)
	}
	f.freeze(t, true, 200)
	appCall(t, f.s, app.AppCredential, "POST", "/members/pull", in, nil, 409)
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"member_sharing": map[string]any{}}, 200)
	appCall(t, f.s, app.AppCredential, "POST", "/members/start", map[string]any{}, nil, 403)
}

func TestP10SharingFields(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	s.avatars = profile.NewAvatars(avatarMongo(t, s.db))
	s.rebuild(t)
	app := f.register(t, "fields")
	sub := f.admit(t, app, "fields").Subject
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{
		"sync_employee_number": true, "sync_display_name": true, "sync_time_zone": true, "sync_avatar": true,
		"member_sharing": map[string]any{"profile_events": true}}, 200)
	var start application.MemberPage
	appCall(t, s, app.AppCredential, "POST", "/members/start", map[string]any{}, &start, 200)
	if count(t, s.db, "SELECT COUNT(*) FROM audit_entry WHERE registration_id=? AND action='registration_configure' AND safe_details->'$.member_sharing.profile_events'=TRUE", app.ID[:]) != 1 {
		t.Fatal("grant audit missing")
	}
	version := func() string { return fmt.Sprint(p06Me(t, s, f.user).Version) }
	patch := func(number string) {
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/me/profile", "", map[string]string{"display_name": "Share test", "employee_number": number, "time_zone": "Europe/Paris", "expected_version": version()}, nil, 200)
	}
	patch("003")
	patch("")
	requestJSON(t, f.user, s.origin, "PATCH", "/v1/profile/time-zone", "", map[string]string{"time_zone": "UTC", "expected_version": version()}, nil, 200)
	const path = "/v1/profile/avatar"
	assertStatus(t, resourceRequest(t, f.user, s.origin, "PUT", path, "", strconv.Quote(version()), uuid.NewString(), "image/png", samplePNG(t, 32)), 200)
	assertStatus(t, resourceRequest(t, f.user, s.origin, "DELETE", path, "", strconv.Quote(version()), uuid.NewString(), "", nil), 200)
	in := map[string]any{"stream_epoch": start.Epoch}
	var page application.MemberPage
	appCall(t, s, app.AppCredential, "POST", "/members/pull", in, &page, 200)
	want := [][]string{{"display_name", "employee_number", "time_zone"}, {"employee_number"}, {"time_zone"}, {"avatar"}, {"avatar"}}
	if len(page.Events) != len(want) {
		t.Fatalf("events %+v", page)
	}
	for i, e := range page.Events {
		if e.Subject != sub || e.Type != "profile_changed" || e.Sequence != uint64(i+1) || !slices.Equal(e.Fields, want[i]) {
			t.Fatalf("event %+v", e)
		}
	}
	var current application.KnownSubject
	appCall(t, s, app.AppCredential, "GET", "/subjects/"+sub, nil, &current, 200)
	if current.EmployeeNumber != "" || current.TimeZone != "UTC" || current.DisplayName != "Share test" || len(current.AvatarThumbnail) != 0 {
		t.Fatal("stale projection")
	}
	if count(t, s.db, "SELECT COUNT(*) FROM outbox_event WHERE registration_id=?", app.ID[:]) != 0 {
		t.Fatal("duplicate delivery")
	}
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"sync_avatar": false}, 200)
	appCall(t, s, app.AppCredential, "POST", "/members/pull", in, nil, 409)
	if count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", app.ID[:]) != 0 {
		t.Fatal("stale pending messages")
	}
}

func TestP10SharingTransfer(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	source := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "History grant")
	target := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "Outside history")
	staff := consolePerson(t, f, f.owner.Base, "Transferred")
	app := f.register(t, "history")
	policy := map[string]any{"history_org_ids": []uuid.UUID{source}, "history_from": "2020-01-01T00:00:00Z"}
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"member_sharing": policy}, 200)
	call := func(action string, in map[string]any, status int) application.MemberPage {
		t.Helper()
		var out application.MemberPage
		appCall(t, s, app.AppCredential, "POST", "/members/"+action, in, &out, status)
		return out
	}
	call("start", map[string]any{}, 403)
	call("history", map[string]any{}, 200)
	policy["history_events"] = true
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"member_sharing": policy}, 200)
	start := call("start", map[string]any{}, 200)
	in := map[string]any{"stream_epoch": start.Epoch}
	call("subjects", in, 403)
	membership := p06Member(t, f, source, staff.id)
	var transfer operation.Result
	requestJSON(t, staff.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]any{
		"kind": "transfer", "target_org_id": target, "old_membership_id": membership, "reason": "P10 tested transfer",
	}, &transfer, 200)
	for i, side := range []struct {
		org  uuid.UUID
		name string
	}{{source, "source"}, {target, "target"}} {
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/requests/"+transfer.ID.String()+"/decisions", "", map[string]any{
			"acting_org_id": side.org, "side": side.name, "decision": "approve", "expected_version": fmt.Sprint(i + 1),
			"reason": "Confirm P10 transfer",
		}, nil, 200)
	}

	page := call("pull", in, 200)
	if len(page.Events) != 2 {
		t.Fatalf("unexpected transfer events %+v", page)
	}
	for _, e := range page.Events {
		if e.Org != source || e.Membership != membership {
			t.Fatalf("scope leak %+v", e)
		}
	}
	p06Member(t, f, source, consolePerson(t, f, f.owner.Base, "Other").id)
	in["limit"] = 1
	found := false
	for i := 0; i < 10; i++ {
		part := call("history", in, 200)
		if len(part.History) != 1 || part.History[0].Org != source {
			t.Fatalf("page escaped scope %+v", part)
		}
		m := part.History[0]
		if m.ID == membership {
			found = m.End != nil && m.Version == 2
		}
		if part.Next == "" {
			break
		}
		in["after"] = part.Next
	}
	if !found {
		t.Fatal("departed member missing")
	}
}
