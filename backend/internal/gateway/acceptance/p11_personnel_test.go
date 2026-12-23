package acceptance_test

import (
	"errors"
	"io"
	"net/http"
	"open-auth/appstreams"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/directorypilot"
)

func startStream(t *testing.T, f m3Fixture, cred, s string) application.StreamResult {
	t.Helper()
	var v application.StreamResult
	appCall(t, f.s, cred, "GET", "/streams/"+s+"/status", nil, &v, 200)
	appCall(t, f.s, cred, "POST", "/streams/"+s+"/start", map[string]any{"authorization_version": v.Authorization, "epoch": v.Epoch}, &v, 200)
	return v
}

type hrFixture struct {
	lead, editor, reviewer   consoleIdentity
	leadID, editID, reviewID uuid.UUID
}

func setupHR(t *testing.T, f m3Fixture) hrFixture { return issueHRFixture(t, f, false) }
func issueHRFixture(t *testing.T, f m3Fixture, local bool) hrFixture {
	t.Helper()
	create := func(name string) consoleIdentity {
		if !local {
			return consolePerson(t, f, f.owner.Base, name)
		}
		var person, action operation.Result
		requestJSON(t, f.user, f.s.origin, "POST", "/v1/management/accounts", "", map[string]any{"acting_org_id": f.owner.Base, "display_name": name, "reason": "HR fixture"}, &person, 200)
		requestJSON(t, f.user, f.s.origin, "POST", memberEndpoint+person.ID.String()+"/credential-actions", "", map[string]any{"acting_org_id": f.owner.Base, "purpose": "activate", "channel": "in_person", "identity_verified": true, "current_password": f.password, "reason": "HR fixture"}, &action, 200)
		b := newBrowser(t)
		password := testSecret(24)
		requestJSON(t, b, f.s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{"action_code": action.Action, "new_password": password}, nil, 200)
		loginBrowser(t, b, f.s.origin, person.Login, password, nil)
		return consoleIdentity{id: person.ID, Login: person.Login, Password: password, browser: b}
	}

	t.Helper()
	base := f.owner.Base
	h := hrFixture{lead: create("HR lead"), editor: create("HR editor"), reviewer: create("HR reviewer")}
	fields := []string{"employment", "staff", "position", "contract", "type", "history", "files", "audit", "export"}
	issue := func(actor *http.Client, id uuid.UUID, role string) uuid.UUID {
		t.Helper()
		var out operation.Result
		scope := platform.HRScope{Fields: fields}
		if role == "lead" {
			scope = platform.HRScope{Fields: []string{"confirm"}, Delegate: fields}
		}
		in := platform.GrantWrite{Action: "issue", Reason: "synthetic authorization", HRGrant: platform.HRGrant{Base: base, Account: id, Role: role, Scope: scope, Authority: h.leadID}}
		requestJSON(t, actor, f.s.origin, "POST", "/v1/personnel/grants", "", in, &out, 200)
		return out.ID
	}
	h.leadID = issue(f.user, h.lead.id, "lead")
	h.editID = issue(h.lead.browser, h.editor.id, "editor")
	h.reviewID = issue(h.lead.browser, h.reviewer.id, "reviewer")
	return h
}
func (h hrFixture) apply(t *testing.T, f m3Fixture, in platform.Proposal) operation.Result {
	t.Helper()
	var v platform.Preview
	in.Grant = h.editID
	in.Base = f.owner.Base
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", in, &v, 200)
	in.Preview = v.Token
	var result operation.Result
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", in, &result, 200)
	d := platform.HRDecision{ID: in.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "verified"}
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, &result, 200)
	return result
}
func proposal(id uuid.UUID, facts ...personnel.Fact) platform.Proposal {
	return platform.Proposal{ID: uuid.New(), Person: id, Changes: facts, Reason: "synthetic record", Basis: "fixture", Effective: time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)}
}
func (h hrFixture) employment(t *testing.T, f m3Fixture, id uuid.UUID, date string) {
	t.Helper()
	v := count(t, f.s.db, "SELECT COALESCE(MAX(version),0) FROM personnel_root WHERE person_id=?", id[:])
	in := proposal(id, personnel.Fact{ID: id, Kind: "employment", From: date})
	in.Version = uint64(v)
	if out := h.apply(t, f, in); out.State != "effective" {
		t.Fatal(out)
	}
}
func p11SelfDate(t *testing.T, f m3Fixture, b *http.Client) string {
	t.Helper()
	var out platform.Page[platform.HRPerson]
	requestJSON(t, b, f.s.origin, "POST", "/v1/personnel/query", "", map[string]string{"view": "self"}, &out, 200)
	if len(out.Data) != 1 {
		t.Fatal("missing self")
	}
	date, _ := out.Data[0].Fields["employment_start"].Value.(string)
	return date
}
func TestP11PersonnelStream(t *testing.T) {
	f := newM3Fixture(t)
	base := f.owner.Base
	h := setupHR(t, f)
	var pending operation.Result
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/management/accounts", "", map[string]any{"acting_org_id": base, "display_name": "P11 pending", "reason": "P11 test"}, &pending, 200)
	sqlExec(t, f.s.db, "UPDATE membership SET started_at='2019-06-01' WHERE account_id=?", pending.ID[:])
	pilot := p06Pilot(t, f, "p11-hr", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{base}, false, nil)
	if e := pilot.node.SyncDirectory(t.Context()); e != nil {
		t.Fatal(e)
	}
	fields := []string{"employment_start", "staff_number"}
	policy := map[string]any{"read": fields, "subscribe": []string{"employment_start"}, "history_org_ids": []uuid.UUID{base}, "from": "2019-01-01T00:00:00Z", "org_ids": []uuid.UUID{base}, "expires_at": time.Now().UTC().Add(time.Hour).Truncate(time.Second), "purpose": "fixture"}
	var confirm operation.Result
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": pilot.app.ID, "expected_version": "2", "policy": policy}, &confirm, 200)
	policy["confirmation_id"] = confirm.ID
	f.lifecycle(t, pilot.app.ID, "", "configure", "2", map[string]any{"sync_avatar": true}, 200)
	f.lifecycle(t, pilot.app.ID, "", "configure", "3", map[string]any{"streams": map[string]any{"personnel": policy}}, 403)
	delete(policy, "confirmation_id")
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": pilot.app.ID, "expected_version": "3", "policy": policy}, &confirm, 200)
	policy["confirmation_id"] = confirm.ID
	f.lifecycle(t, pilot.app.ID, "", "configure", "3", map[string]any{"streams": map[string]any{"personnel": policy}}, 200)
	s := startStream(t, f, pilot.app.AppCredential, "personnel")
	call := func(action string, params map[string]any, status int) application.StreamResult {
		t.Helper()
		var out application.StreamResult
		appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/"+action, params, &out, status)
		return out
	}
	params := map[string]any{"epoch": s.Epoch, "authorization_version": s.Authorization}
	if page := call("page", params, 200); len(page.People) == 0 || len(page.Coverage[pending.ID]) != 1 {
		t.Fatal("empty baseline")
	}
	if v := call("read", map[string]any{"person_id": pending.ID}, 200); v.Personnel.Fields["employment_start"].State != "unknown" {
		t.Fatal(v)
	}
	in := proposal(pending.ID, personnel.Fact{ID: pending.ID, Kind: "employment", From: "2020-01-01"}, personnel.Fact{ID: uuid.New(), Kind: "staff", Employment: pending.ID, From: "2020-01-01", Value: "00a"})
	h.apply(t, f, in)
	if v := call("pull", params, 200); len(v.Events) != 1 || v.Events[0].Person != pending.ID {
		t.Fatal(v)
	}
	params["person_id"] = pending.ID
	if v := call("read", params, 200); len(v.Personnel.Fields) != 1 || v.Personnel.Fields["employment_start"].State != "verified" {
		t.Fatal(v)
	}
	first := call("read", map[string]any{"person_id": pending.ID, "limit": 1}, 200)
	if first.Next == "" || len(first.Personnel.History) != 1 || first.Personnel.History[0].Fields["employment_start"].State != "unknown" {
		t.Fatal(first)
	}
	more := map[string]any{"person_id": pending.ID, "limit": 1, "after": first.Next}
	second := call("read", more, 200)
	if second.Next != "" || second.Personnel.Version != first.Personnel.Version || len(second.Personnel.History) != 1 || second.Personnel.History[0].Fields["employment_start"].State != "verified" {
		t.Fatal(second)
	}
	call("read", map[string]any{"person_id": pending.ID, "limit": 2, "after": first.Next}, 400)
	delete(params, "person_id")
	params["ack_seq"] = "2"
	call("ack", params, 400)
	params["ack_seq"] = "1"
	call("ack", params, 200)
	call("ack", params, 200)
	for _, stmt := range strings.Split(appstreams.Schema, ";") {
		if strings.TrimSpace(stmt) != "" {
			sqlExec(t, pilot.db, stmt)
		}
	}
	loseStart, loseAck, omitWatermark := true, true, false
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		res, e := http.DefaultTransport.RoundTrip(r)
		if e != nil {
			return nil, e
		}
		if omitWatermark && strings.HasSuffix(r.URL.Path, "/status") {
			data, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				return nil, err
			}
			body := strings.Replace(string(data), `"committed_seq"`, `"missing_seq"`, 1)
			res.Body = io.NopCloser(strings.NewReader(body))
			res.ContentLength = int64(len(body))
		}
		if strings.HasSuffix(r.URL.Path, "/start") && loseStart {
			loseStart = false
			res.Body.Close()
			return nil, errors.New("fixture: lost start response")
		}
		if strings.HasSuffix(r.URL.Path, "/ack") && loseAck {
			loseAck = false
			res.Body.Close()
			return nil, errors.New("fixture: lost ack response")
		}
		return res, nil
	})}
	replica := appstreams.Consumer{DB: pilot.db, Issuer: f.s.origin, Registration: pilot.app.ID.String(), Stream: "personnel", Credential: pilot.app.AppCredential, Client: client}
	if e := replica.Sync(t.Context()); e != nil {
		t.Fatal(e)
	}
	if raw, e := replica.Read(t.Context(), pending.ID.String()); e != nil || strings.Contains(string(raw), "staff_number") || !strings.Contains(string(raw), "2020-01-01") {
		t.Fatal("replica", e)
	}
	in = proposal(pending.ID, personnel.Fact{ID: pending.ID, Kind: "employment", From: "2019-01-01"})
	in.Version = 1
	h.apply(t, f, in)
	call("read", more, 409)
	// A pending correction must block the old value even when status omits
	// the only nonzero watermark. Neither the local lease nor ACK may advance.
	omitWatermark = true
	if raw, err := replica.Read(t.Context(), pending.ID.String()); !errors.Is(err, appstreams.ErrUnavailable) || len(raw) != 0 {
		t.Fatal("incomplete status allowed stale read", err)
	}
	sqlExec(t, pilot.db, "UPDATE open_auth_member_stream SET fresh_at=NULL")
	if err := replica.Sync(t.Context()); !errors.Is(err, appstreams.ErrUnavailable) || !loseAck ||
		count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_member_stream WHERE installed AND fresh_at IS NULL AND seq=0") != 1 {
		t.Fatal("incomplete status advanced replica", err)
	}
	omitWatermark = false
	if e := replica.Sync(t.Context()); e == nil || loseStart || loseAck {
		t.Fatal("response-loss fixture was not exercised")
	}
	// A second worker takes over the same database after a lost ACK.
	replica.Client = http.DefaultClient
	if e := replica.Sync(t.Context()); e != nil {
		t.Fatal(e)
	}
	if raw, e := replica.Read(t.Context(), pending.ID.String()); e != nil || !strings.Contains(string(raw), "2019-01-01") {
		t.Fatal("updated replica", e)
	}
	call("ack", params, 409)
	// Corrupted staging cannot become an active projection.
	sqlExec(t, pilot.db, "UPDATE open_auth_member_stream SET installed=FALSE")
	sqlExec(t, pilot.db, "DELETE FROM open_auth_member_stream_value")
	if e := replica.Sync(t.Context()); e != nil {
		t.Fatal(e)
	}
	if raw, e := replica.Read(t.Context(), pending.ID.String()); e != nil || !strings.Contains(string(raw), "2019-01-01") {
		t.Fatal("staging rebuild failed", e)
	}
	f.lifecycle(t, pilot.app.ID, "", "configure", "4", map[string]any{"streams": map[string]any{"personnel": map[string]any{}}}, 200)
	call("ack", params, 403)
	if !errors.Is(replica.Sync(t.Context()), appstreams.ErrRevoked) || count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_member_stream_value") != 0 {
		t.Fatal("revocation did not purge replica")
	}
	// Closing the registration invalidates its credential, so operator cleanup
	// verifies the terminal state through the independent management session.
	delete(policy, "confirmation_id")
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": pilot.app.ID, "expected_version": "5", "policy": policy}, &confirm, 200)
	policy["confirmation_id"] = confirm.ID
	f.lifecycle(t, pilot.app.ID, "", "configure", "5", map[string]any{"streams": map[string]any{"personnel": policy}}, 200)
	if err := replica.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := replica.PurgeClosed(t.Context(), f.admin); !errors.Is(err, appstreams.ErrUnavailable) {
		t.Fatal("active registration accepted for cleanup", err)
	}
	closeResult := f.lifecycle(t, pilot.app.ID, "", "close", "6", nil, 200)
	if n := count(t, f.s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND JSON_CONTAINS(changes, JSON_OBJECT('action','personnel_sharing','result','revoked'))", closeResult.Operation[:]); n != 2 {
		t.Fatalf("close sharing recipients = %d", n)
	}
	if _, err := replica.Read(t.Context(), pending.ID.String()); !errors.Is(err, appstreams.ErrUnavailable) {
		t.Fatal("closed credential", err)
	}
	if _, err := replica.PurgeClosed(t.Context(), f.user); !errors.Is(err, appstreams.ErrUnavailable) {
		t.Fatal("unconfirmed closure", err)
	}
	for _, expected := range []bool{true, false} {
		if removed, err := replica.PurgeClosed(t.Context(), f.admin); err != nil || removed != expected {
			t.Fatal("confirmed close cleanup", removed, err)
		}
	}
	for _, table := range []string{"open_auth_member_stream", "open_auth_member_stream_value", "open_auth_member_stream_review"} {
		if n := count(t, pilot.db, "SELECT COUNT(*) FROM "+table); n != 0 {
			t.Fatalf("retained %d rows in %s", n, table)
		}
	}
}

func TestP11StreamIsolation(t *testing.T) {
	f := newM3Fixture(t)
	name := "p11-streams"
	app := f.register(t, name)
	base := f.owner.Base
	fields := map[string]any{"platform_profile": map[string]any{"read": []string{"display_name", "time_zone"}, "subscribe": []string{"display_name"}}, "membership_history": map[string]any{"read": []string{"membership"}, "subscribe": []string{"membership"}, "history_org_ids": []uuid.UUID{base}, "from": time.Now().UTC().Add(-time.Hour).Truncate(time.Second)}}
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"streams": fields}, 200)
	f.admit(t, app, name)
	cred := app.AppCredential
	profile := startStream(t, f, cred, "platform_profile")
	history := startStream(t, f, cred, "membership_history")
	if profile.Epoch == history.Epoch || !history.Ready || !profile.Ready {
		t.Fatal("streams not independent")
	}
	args := func(v application.StreamResult) map[string]any {
		return map[string]any{"epoch": v.Epoch, "authorization_version": v.Authorization}
	}
	var page application.StreamResult
	appCall(t, f.s, cred, "POST", "/streams/membership_history/page", args(history), &page, 200)
	if len(page.Memberships) == 0 {
		t.Fatal("missing history")
	}
	appCall(t, f.s, cred, "POST", "/streams/platform_profile/page", args(profile), &page, 200)
	if len(page.Subjects) == 0 {
		t.Fatal("missing subject")
	}
	sub := page.Subjects[0]
	appCall(t, f.s, cred, "POST", "/streams/platform_profile/page", args(history), nil, 409)
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"streams": map[string]any{"platform_profile": map[string]any{}}}, 200)
	appCall(t, f.s, cred, "POST", "/streams/platform_profile/page", args(profile), nil, 403)
	appCall(t, f.s, cred, "POST", "/streams/membership_history/page", args(history), &page, 200)
	for _, path := range []string{"/directory/status", "/subjects/" + sub, "/members/status"} {
		appCallAt(t, f.s.origin, "/v2/application", cred, "GET", path, nil, nil, 404)
	}
}

func TestP11SameMembershipScope(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	a := p06Organization(t, f, base, f.owner.ID, "department", "Department A")
	b := p06Organization(t, f, base, f.owner.ID, "department", "Department B")
	member := consolePerson(t, f, b, "Two departments")
	pilot := p06Pilot(t, f, "p11-scope", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{a}, true, nil)
	if e := pilot.node.SyncDirectory(t.Context()); e != nil {
		t.Fatal(e)
	}
	grant := func(org uuid.UUID, version string) {
		policy := map[string]any{"read": []string{"employment_start", "staff_number"}, "subscribe": []string{"employment_start"}, "org_ids": []uuid.UUID{org}, "purpose": "scope test", "expires_at": time.Now().UTC().Truncate(time.Second).Add(time.Hour)}
		var confirm operation.Result
		requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": pilot.app.ID, "expected_version": version, "policy": policy}, &confirm, 200)
		policy["confirmation_id"] = confirm.ID
		f.lifecycle(t, pilot.app.ID, "", "configure", version, map[string]any{"streams": map[string]any{"personnel": policy}}, 200)
	}
	call := func(action string, body map[string]any, status int) application.StreamResult {
		t.Helper()
		var result application.StreamResult
		appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/"+action, body, &result, status)
		return result
	}
	read := func(id uuid.UUID, status int) { t.Helper(); call("read", map[string]any{"person_id": id}, status) }
	grant(b, "2")
	read(member.id, 404)
	p06Member(t, f, a, member.id)
	read(member.id, 404) // two direct memberships cannot be spliced across grants
	grant(a, "3")
	read(f.owner.ID, 404) // duties in A without a direct membership
	read(member.id, 200)
	h.employment(t, f, member.id, "2018-01-02")
	s := startStream(t, f, pilot.app.AppCredential, "personnel")
	params := map[string]any{"epoch": s.Epoch, "authorization_version": s.Authorization}
	// A field hidden from the subscription changes before the first page.
	in := proposal(member.id, personnel.Fact{ID: uuid.New(), Kind: "staff", Value: "0001", From: "2019-01-01"})
	in.Version = 1
	h.apply(t, f, in)
	if v := call("pull", params, 200); v.High != 0 || len(v.Events) != 0 {
		t.Fatal("hidden staff field advanced employment stream")
	}
	if v := call("read", map[string]any{"person_id": member.id}, 200); v.Personnel.Fields["staff_number"].Value != "0001" {
		t.Fatal("read-only field missing")
	}
	if v := call("page", params, 200); len(v.People) != 1 || v.People[0] != member.id {
		t.Fatal("scope intersection", v.People)
	}
	p06Configure(t, f, f.admin, pilot.app.ID, "4", directorypilot.Administrative, "none", "maintenance", false, nil, 200)
	read(member.id, 403)
	p06Configure(t, f, f.admin, pilot.app.ID, "5", directorypilot.Administrative, "mirror", "maintenance", false, []uuid.UUID{a}, 200)
	if e := pilot.node.SyncDirectory(t.Context()); e != nil {
		t.Fatal(e)
	}
	read(member.id, 403)
}
