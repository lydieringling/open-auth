package acceptance_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/appdirectory"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
	"open-auth/internal/directorypilot"
)

const p07Migration = "021_organization_source.sql"

func TestP07OrganizationSource(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	base := f.owner.Base
	source := p06Organization(t, f, base, f.owner.ID, "department", "Fixture source")
	target := p06Organization(t, f, base, f.owner.ID, "department", "Fixture target")
	staff := consolePerson(t, f, base, "Fixture same name")
	membership := p06Member(t, f, source, staff.id)
	var pending operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/accounts", "", map[string]any{
		"acting_org_id": target, "display_name": "Fixture same name", "reason": "Generated pending roster member",
	}, &pending, 200)
	check := map[string]any{
		"as_of": time.Now().UTC().Add(24 * time.Hour).Format(time.DateOnly), "time_zone": "Etc/GMT-8", "source": "P07 generated roster",
		"people": []platform.RosterCandidate{
			{SourceID: "generated-1", Name: "Fixture same name", Org: source, Account: staff.id},
			{SourceID: "generated-2", Name: "Fixture same name", Org: target, Account: pending.ID},
			{SourceID: "generated-1", Name: "Fixture same name", Org: source, Account: pending.ID},
			{SourceID: "unknown", Name: "Fixture unknown", Org: uuid.New()},
		},
	}
	var roster platform.RosterCheck
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/organizations/"+base.String()+"/roster-check", "", check, &roster, 200)
	codes := map[string]bool{}
	for _, issue := range roster.Issues {
		codes[issue.Code] = true
	}
	for _, code := range []string{"same_display_name", "duplicate_relationship", "unknown_organization", "account_mapping_conflict"} {
		if !codes[code] {
			t.Errorf("generated roster did not report %s: %+v", code, roster)
		}
	}
	var pendingMember platform.MemberDetail
	requestJSON(t, f.admin, s.origin, "GET", "/v1/management/accounts/"+pending.ID.String(), "", nil, &pendingMember, 200)
	if !pendingMember.InRoster || pendingMember.State != "pending" {
		t.Fatal("pending account was omitted from the roster")
	}

	const orgs = "/v1/management/organizations/"
	positionPath := orgs + base.String() + "/positions"
	position := map[string]any{"code": "TEST-P07", "name": "Fixture operator", "enabled": true, "reason": "Generated position"}
	requestJSON(t, staff.browser, s.origin, "POST", positionPath, "", position, nil, 403)
	var item operation.Result
	requestJSON(t, f.user, s.origin, "POST", positionPath, "", position, &item, 200)
	requestJSON(t, f.user, s.origin, "POST", positionPath, "", position, nil, 409)
	assignment := "/v1/management/memberships/" + membership.String() + "/position"
	assign := map[string]any{"acting_org_id": source, "position_id": item.ID, "expected_version": "1", "reason": "Generated assignment"}
	requestJSON(t, staff.browser, s.origin, "POST", assignment, "", assign, nil, 403)
	requestJSON(t, f.user, s.origin, "POST", assignment, "", assign, nil, 200)
	requestJSON(t, f.user, s.origin, "POST", assignment, "", assign, nil, 409)

	pilot := p06Pilot(t, f, "p07-organization", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{source}, false, nil)
	path := "/v1/management/registrations/" + pilot.app.ID.String() + "/directory"
	config := map[string]any{"mapping_mode": "complete", "permission": "mirror", "local_accounts": "maintenance",
		"include_positions": true, "root_ids": []uuid.UUID{source}, "expected_version": "2", "reason": "Verify field-specific projection"}
	requestJSON(t, f.admin, s.origin, "POST", path, "", config, nil, 200)
	sync := func() {
		t.Helper()
		if err := pilot.node.SyncDirectory(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if count(t, pilot.db, `SELECT COUNT(*) FROM open_auth_directory_relation WHERE id=? AND position_code='TEST-P07'
		AND valid_from IS NOT NULL`, membership.String()) != 1 ||
		count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_directory_relation WHERE organization_id<>?", source.String()) != 0 {
		t.Fatal("authorized snapshot lacked the label or crossed its root")
	}
	edited := map[string]any{"position_id": item.ID, "name": "Fixture renamed", "enabled": true,
		"expected_version": "1", "reason": "Fixture rename"}
	requestJSON(t, f.user, s.origin, "POST", positionPath, "", edited, nil, 200)
	sync()
	if count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_directory_relation WHERE id=? AND position_name='Fixture renamed' AND position_version=2",
		membership.String()) != 1 {
		t.Fatal("incremental projection omitted the updated label")
	}
	oldEpoch := pilot.status(t, s).Epoch
	config["expected_version"], config["include_positions"] = "3", false
	requestJSON(t, f.admin, s.origin, "POST", path, "", config, nil, 200)
	sync()
	if pilot.status(t, s).Epoch == oldEpoch || count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_directory_relation WHERE position_code IS NOT NULL") != 0 {
		t.Fatal("field revocation did not rebuild and clear the projection")
	}
	edited["expected_version"], edited["enabled"] = "2", false
	requestJSON(t, f.user, s.origin, "POST", positionPath, "", edited, nil, 200)
	assign["expected_version"] = "2"
	requestJSON(t, f.user, s.origin, "POST", assignment, "", assign, nil, 404)
	requestJSON(t, staff.browser, s.origin, "GET", orgs+source.String()+"/positions", "", nil, nil, 403)

	var before time.Time
	if err := s.db.QueryRow("SELECT UTC_TIMESTAMP(6)").Scan(&before); err != nil {
		t.Fatal(err)
	}
	var transfer operation.Result
	requestJSON(t, staff.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]any{
		"kind": "transfer", "target_org_id": target, "old_membership_id": membership, "reason": "P07 tested transfer",
	}, &transfer, 200)
	for i, side := range []struct {
		org  uuid.UUID
		name string
	}{{source, "source"}, {target, "target"}} {
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/requests/"+transfer.ID.String()+"/decisions", "", map[string]any{
			"acting_org_id": side.org, "side": side.name, "decision": "approve", "expected_version": fmt.Sprint(i + 1),
			"reason": "Confirm P07 transfer",
		}, nil, 200)
	}
	historyPath := "/v1/management/accounts/" + staff.id.String() + "/membership-history"
	var history []platform.RosterRelationship
	requestJSON(t, f.admin, s.origin, "GET", historyPath, "", nil, &history, 200)
	var old, newRelation platform.RosterRelationship
	for _, relation := range history {
		if relation.ID == membership {
			old = relation
		}
		if relation.Organization == target {
			newRelation = relation
		}
	}
	if len(history) != 3 || len(old.Positions) != 1 || old.Positions[0].ValidUntil == nil ||
		len(old.Revisions) != 2 || old.Revisions[0].ValidUntil == nil || len(newRelation.Revisions) != 1 ||
		!old.Revisions[0].ValidUntil.Equal(newRelation.Revisions[0].ValidFrom) ||
		!old.Positions[0].ValidUntil.Equal(newRelation.Revisions[0].ValidFrom) || old.Positions[0].AssignedName != "Fixture operator" {
		t.Fatalf("transfer did not preserve a single business boundary or the prior assignment: %+v", history)
	}
	requestJSON(t, f.admin, s.origin, "GET", historyPath+"?at="+url.QueryEscape(before.Format(time.RFC3339Nano)), "", nil, &history, 200)
	if len(history) != 2 {
		t.Fatalf("history at the event had %d relationships, want original and retained memberships", len(history))
	}
	correction := map[string]any{"acting_org_id": source, "account_id": staff.id, "membership_id": membership, "expected_version": "2",
		"valid_from": old.Revisions[0].ValidFrom.Add(-time.Second), "valid_until": old.Revisions[0].ValidUntil, "reason": "Reconciled generated effective time"}
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/memberships/history", "", correction, nil, 200)
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/memberships/history", "", correction, nil, 409)
	if count(t, s.db, "SELECT COUNT(*) FROM membership_revision WHERE membership_id=?", membership[:]) != 3 {
		t.Fatal("correction replaced a previous revision")
	}
	t.Log("A01-A04 generated roster discrepancies, pending person, dictionary/assignment, snapshot/delta field revocation and transfer history")
}

func TestP07OpenRoster(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	other := createTestBase(t, s, f.admin, f.adminPassword, "Fixture other base")
	base := f.owner.Base
	org := p06Organization(t, f, base, f.owner.ID, "department", "Fixture open roster")
	child := p06Organization(t, f, org, f.owner.ID, "group", "Fixture closed child")
	viewer := consolePerson(t, f, base, "Fixture authorized viewer")
	noMember := consolePerson(t, f, base, "Fixture no longer a member")
	me := p06Me(t, s, noMember.browser)
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/memberships", "", map[string]any{
		"acting_org_id": base, "account_id": noMember.id, "membership_id": me.Memberships[0].ID, "reason": "Retain base only",
	}, nil, 200)
	for i := range 51 {
		id, rel := uuid.New(), uuid.New()
		sqlExec(t, s.db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at)
			VALUES (?,?,?,?,'pending',UTC_TIMESTAMP(6))`, id[:], base[:], "p07-open-"+id.String(), fmt.Sprintf("Fixture generated name %02d", i))
		sqlExec(t, s.db, "INSERT INTO membership (id,account_id,org_id,started_at) VALUES (?,?,?,UTC_TIMESTAMP(6))", rel[:], id[:], org[:])
	}
	tree := "/v1/management/directory/"
	list := tree + org.String() + "/open-members"
	requestJSON(t, viewer.browser, s.origin, "GET", tree+child.String()+"/path", "", nil, nil, 200)
	requestJSON(t, viewer.browser, s.origin, "GET", list, "", nil, nil, 403)
	visibility := "/v1/management/organizations/" + org.String() + "/roster-visibility"
	data := map[string]any{"roster_open": true, "expected_version": "1", "reason": "Generated open roster"}
	requestJSON(t, viewer.browser, s.origin, "POST", visibility, "", data, nil, 403)
	key := uuid.NewString()
	requestJSON(t, f.user, s.origin, "POST", visibility, key, data, nil, 200)
	requestJSON(t, f.user, s.origin, "POST", visibility, key, data, nil, 200)
	requestJSON(t, f.user, s.origin, "POST", visibility, "", data, nil, 409)
	var page platform.Page[map[string]any]
	res, err := viewer.browser.Get(s.origin + list)
	if err != nil {
		t.Fatal(err)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("open roster may be cached")
	}
	readJSONResponse(t, res, &page, 200)
	if len(page.Data) != 50 || len(page.Data[0]) != 1 || page.Data[0]["display_name"] == nil || page.Next == "" {
		t.Fatalf("open roster is not the minimum projection: %+v", page)
	}
	next := list + "?cursor=" + url.QueryEscape(page.Next)
	requestJSON(t, viewer.browser, s.origin, "GET", next, "", nil, nil, 200)
	requestJSON(t, viewer.browser, s.origin, "GET", tree+child.String()+"/open-members", "", nil, nil, 403)
	requestJSON(t, viewer.browser, s.origin, "GET", "/v1/management/me/organizations/"+org.String()+"/members", "", nil, nil, 403)
	requestJSON(t, other.user, s.origin, "GET", list, "", nil, nil, 403)
	requestJSON(t, noMember.browser, s.origin, "GET", list, "", nil, nil, 403)
	requestJSON(t, newBrowser(t), s.origin, "GET", list, "", nil, nil, 401)
	data["roster_open"], data["expected_version"] = false, "2"
	requestJSON(t, f.user, s.origin, "POST", visibility, "", data, nil, 200)
	requestJSON(t, viewer.browser, s.origin, "GET", next, "", nil, nil, 403)
	requestJSON(t, viewer.browser, s.origin, "GET", list, "", nil, nil, 403)
	t.Log("A05/A06 base tree, per-organization name projection, no-store, same-key replay and former cursor revocation")
}

func TestP07MappingTransition(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	pilot := p06Pilot(t, f, "p07-mode", directorypilot.Production, "lookup", "unmapped", nil, false, nil)
	ops := pilot.maintainer(t)
	identity := appdirectory.Identity{Issuer: s.origin, Subject: f.owner.ID.String()}
	var local, mapped struct{ ID string }
	requestJSON(t, ops, pilot.origin, "POST", "/personnel", "", map[string]any{"display_name": "Fixture local"}, &local, 201)
	person := map[string]any{"display_name": "Fixture mapped", "identity": identity}
	requestJSON(t, ops, pilot.origin, "POST", "/personnel", "", person, &mapped, 201)
	requestJSON(t, ops, pilot.origin, "POST", "/personnel/import", "", map[string]any{"people": []any{person}}, nil, 409)
	p06Configure(t, f, f.admin, pilot.app.ID, "2", "administrative", "lookup", "maintenance", false, nil, 409)
	review := func(action string, code int) {
		t.Helper()
		requestJSON(t, ops, pilot.origin, "POST", "/ops/mapping-transition", "", map[string]string{"action": action}, nil, code)
	}
	review("pause", 200)
	requestJSON(t, ops, pilot.origin, "POST", "/personnel", "", map[string]string{"display_name": "Blocked while paused"}, nil, 409)
	review("confirm", 409)
	requestJSON(t, ops, pilot.origin, "POST", "/personnel/"+local.ID+"/disable", "", nil, nil, 200)
	sqlExec(t, pilot.db, `CREATE TRIGGER p07_reject_mapping_audit BEFORE INSERT ON pilot_audit FOR EACH ROW
		SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test: mapping review audit unavailable'`)
	review("confirm", 503)
	p06Configure(t, f, f.admin, pilot.app.ID, "2", "administrative", "lookup", "maintenance", false, nil, 409)
	sqlExec(t, pilot.db, "DROP TRIGGER p07_reject_mapping_audit")
	review("confirm", 200)
	p06Configure(t, f, f.admin, pilot.app.ID, "2", "administrative", "lookup", "maintenance", false, nil, 200)
	status := pilot.status(t, s)
	if status.MappingMode != "complete" || status.Permission != "lookup" || status.ScopeVersion != 3 {
		t.Fatalf("independent mode and directory permission were not applied: %+v", status)
	}
	appCall(t, s, pilot.app.AppCredential, "POST", "/directory/mapping-review", map[string]any{"scope_version": "2", "prepared": true}, nil, 409)
	review("resume", 200)
	requestJSON(t, ops, pilot.origin, "POST", "/personnel/"+local.ID+"/enable", "", nil, nil, 409)
	requestJSON(t, ops, pilot.origin, "POST", "/personnel/import", "", map[string]any{"people": []map[string]string{{"display_name": "Unmapped batch"}}}, nil, 403)
	if count(t, pilot.db, "SELECT COUNT(*) FROM pilot_person WHERE id=? AND enabled AND platform_person_id=?", mapped.ID, f.owner.ID.String()) != 1 ||
		count(t, pilot.db, "SELECT COUNT(*) FROM pilot_person WHERE id=? AND NOT enabled", local.ID) != 1 {
		t.Fatal("the transition lost or overwrote existing business identifiers")
	}
	p06Configure(t, f, f.admin, pilot.app.ID, "3", "production", "lookup", "maintenance", false, nil, 200)
	review("pause", 200)
	review("confirm", 200)
	p06Configure(t, f, f.admin, pilot.app.ID, "4", "administrative", "lookup", "disabled", false, nil, 200)
	review("resume", 403)
	user := p06PilotLogin(t, s, pilot, f.login, f.password)
	var signedIn struct{ ID string }
	requestJSON(t, user, pilot.origin, "GET", "/protected", "", nil, &signedIn, 200)
	if signedIn.ID != mapped.ID || count(t, pilot.db, "SELECT COUNT(*) FROM pilot_config WHERE NOT writes_paused AND reviewed_version IS NULL") != 1 {
		t.Fatal("verified writes failed to resume without local login")
	}
	t.Log("A07/A08 verified and local rows coexisted, duplicates and failed review rolled back, and complete mapping resumed with and without local maintenance")
}

func TestP07CrossBaseTimeZone(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	other := createTestBase(t, s, f.admin, f.adminPassword, "P07 second application base")
	other.register(t, "p07-other-base")
	pilot := p06Pilot(t, f, "p07-cross", directorypilot.Production, "none", "maintenance", nil, false, nil)
	complete := p06Pilot(t, f, "p07-cross-complete", directorypilot.Administrative, "none", "maintenance", nil, false, nil)
	var created operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/accounts", "", map[string]string{
		"kind": "cross_base", "display_name": "Fixture cross-base", "reason": "Restricted session test",
	}, &created, 200)
	browser := newBrowser(t)
	password := setManagedPassword(t, f, browser, created.ID, "activate")
	loginBrowserTo(t, browser, s.origin, created.Login, password, "/account", nil)
	me := p06Me(t, s, browser)
	if me.TimeZone != "Etc/GMT-8" {
		t.Fatal("default did not persist for a new account")
	}
	requestJSON(t, browser, s.origin, "POST", "/v1/management/me/profile", "", map[string]string{
		"display_name": "Fixture invalid profile", "phone": "555-0980", "time_zone": "Local",
		"expected_version": fmt.Sprint(me.Version),
	}, nil, 400)
	var unchanged profile.View
	requestJSON(t, browser, s.origin, "GET", "/v1/profile", "", nil, &unchanged, 200)
	if unchanged.Display != me.Display || unchanged.Phone != nil || unchanged.TimeZone != me.TimeZone || unchanged.Version != me.Version {
		t.Fatal("an invalid time zone must leave the whole profile update unapplied")
	}
	zone := map[string]string{"time_zone": "Local", "expected_version": fmt.Sprint(me.Version)}
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/time-zone", "", zone, nil, 400)
	zone["time_zone"] = "America/Los_Angeles"
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/time-zone", "", zone, nil, 200)
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/time-zone", "", zone, nil, 409)
	v := p06Me(t, s, browser).Version
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/display-name", "", map[string]string{
		"display_name": "Fixture self-edit", "expected_version": fmt.Sprint(v), "state": "active",
	}, nil, 400)
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/display-name", "", map[string]string{
		"display_name": "Fixture self-edit", "expected_version": fmt.Sprint(v),
	}, nil, 200)
	v = p06Me(t, s, browser).Version
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/phone", "", map[string]any{
		"phone": "555-0970", "expected_version": fmt.Sprint(v),
	}, nil, 200)
	var self profile.View
	requestJSON(t, browser, s.origin, "GET", "/v1/profile", "", nil, &self, 200)
	if self.Phone == nil || *self.Phone != "555-0970" {
		t.Fatal("the restricted session could not set its own phone")
	}
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/phone", "", map[string]any{
		"phone": nil, "expected_version": fmt.Sprint(self.Version),
	}, nil, 200)
	requestJSON(t, browser, s.origin, "GET", "/v1/profile", "", nil, &self, 200)
	if self.Phone != nil {
		t.Fatal("self-service did not clear the phone")
	}
	p06Alias(t, s, browser, "p07-cross-alias", testSecret(24), "", p06Me(t, s, browser).Version, 400)
	p06Alias(t, s, browser, "acceptance-admin", password, "", p06Me(t, s, browser).Version, 409)
	p06Alias(t, s, browser, "p07-cross-alias", password, "", p06Me(t, s, browser).Version, 200)
	assertStatus(t, resourceRequest(t, http.DefaultClient, s.origin, "GET", "/v1/profile", pilot.app.AppCredential, "", "", "", nil), 401)
	secondDevice := newBrowser(t)
	loginBrowser(t, secondDevice, s.origin, "p07-cross-alias", password, nil)
	if profile := p06Me(t, s, secondDevice); profile.ID != created.ID || profile.TimeZone != zone["time_zone"] || profile.Display != "Fixture self-edit" {
		t.Fatalf("preference or stable identity changed on another device: %+v", profile)
	}
	var apps []application.PersonalApplication
	requestJSON(t, secondDevice, s.origin, "GET", "/v1/management/me/applications", "", nil, &apps, 200)
	bases := map[uuid.UUID]bool{}
	for _, app := range apps {
		bases[app.Base] = app.BaseName != "" && app.Available
	}
	if !bases[f.owner.Base] || !bases[other.owner.Base] {
		t.Fatalf("application groups did not correspond to registered bases: %+v", apps)
	}
	for _, target := range []string{"/management/directory", "/management/accounts", "/management/messages", "/management/audit"} {
		requestJSON(t, secondDevice, s.origin, "GET", "/v1"+target, "", nil, nil, 403)
	}
	for _, target := range []string{"/credentials/password", "/credentials/email-binding"} {
		requestJSON(t, secondDevice, s.origin, "POST", "/v1"+target, "", map[string]string{}, nil, 403)
	}
	business := p06PilotLogin(t, s, pilot, "p07-cross-alias", password)
	var person struct{ ID string }
	requestJSON(t, business, pilot.origin, "GET", "/protected", "", nil, &person, 200)
	var last, afterQuick time.Time
	if err := s.db.QueryRow("SELECT last_login_at FROM account WHERE id=?", created.ID[:]).Scan(&last); err != nil {
		t.Fatal(err)
	}
	p06PilotQuickLogin(t, s, pilot, secondDevice, person.ID)
	if err := s.db.QueryRow("SELECT last_login_at FROM account WHERE id=?", created.ID[:]).Scan(&afterQuick); err != nil || !last.Equal(afterQuick) {
		t.Fatal("quick login advanced authentication history")
	}
	var deniedLaunch struct {
		URL string `json:"launch_url"`
	}
	requestJSON(t, secondDevice, s.origin, "POST", "/v1/management/me/applications/"+complete.app.ID.String()+"/launch", "", map[string]string{}, &deniedLaunch, 200)
	authorize := pilotRedirect(t, secondDevice, deniedLaunch.URL)
	callback := pilotRedirect(t, secondDevice, authorize.String())
	requestJSON(t, secondDevice, complete.origin, "GET", callback.RequestURI(), "", nil, nil, 403)
	if count(t, complete.db, "SELECT COUNT(*) FROM pilot_session") != 0 || count(t, complete.db, "SELECT COUNT(*) FROM pilot_person WHERE kind='mapped'") != 0 {
		t.Fatal("a complete-mapping app created a business user without a verified person")
	}
	ops := pilot.maintainer(t)
	var site struct{ ID string }
	requestJSON(t, ops, pilot.origin, "POST", "/organizations", "", map[string]string{"name": "Fixture business location"}, &site, 201)
	requestJSON(t, ops, pilot.origin, "POST", "/relations", "", map[string]string{
		"organization_id": site.ID, "person_id": person.ID, "position": "Fixture local classification",
	}, nil, 201)
	requestJSON(t, business, pilot.origin, "POST", "/activities", "", map[string]string{
		"organization_id": site.ID, "detail": "Fixture stored instant",
	}, nil, 201)
	type activityTime struct {
		At   time.Time `json:"occurred_at"`
		Zone string    `json:"time_zone"`
	}
	var beforeTime, afterTime []activityTime
	requestJSON(t, business, pilot.origin, "GET", "/activities", "", nil, &beforeTime, 200)
	var subject application.KnownSubject
	appCall(t, s, pilot.app.AppCredential, "GET", "/subjects/"+created.ID.String(), nil, &subject, 200)
	if subject.Kind != "cross_base" || subject.Subject != created.ID.String() || subject.TimeZone != "" {
		t.Fatal("ungranted time zone was returned or the stable subject changed")
	}
	f.lifecycle(t, pilot.app.ID, "", "configure", "2", map[string]any{"sync_time_zone": true}, 200)
	appCall(t, s, pilot.app.AppCredential, "GET", "/subjects/"+created.ID.String(), nil, &subject, 200)
	if subject.TimeZone != zone["time_zone"] {
		t.Fatal("authorized read did not return the current time zone")
	}
	requestJSON(t, business, pilot.origin, "GET", "/activities", "", nil, &afterTime, 200)
	if len(beforeTime) != 1 || len(afterTime) != 1 || beforeTime[0].Zone != "UTC" || afterTime[0].Zone != zone["time_zone"] ||
		!beforeTime[0].At.Equal(afterTime[0].At) {
		t.Fatalf("the pilot did not preserve the UTC value through the display preference change: %+v %+v", beforeTime, afterTime)
	}
	zone["time_zone"], zone["expected_version"] = "Etc/GMT-8", fmt.Sprint(p06Me(t, s, browser).Version)
	requestJSON(t, browser, s.origin, "PATCH", "/v1/profile/time-zone", "", zone, nil, 200)
	appCall(t, s, pilot.app.AppCredential, "GET", "/subjects/"+created.ID.String(), nil, &subject, 200)
	if subject.TimeZone != "Etc/GMT-8" {
		t.Fatal("authorized lookup did not see an updated setting")
	}
	p06Alias(t, s, browser, "", password, "", p06Me(t, s, browser).Version, 200)
	if alias := p06Me(t, s, browser).Alias; alias != "" {
		t.Fatal("the restricted session could not clear its alias")
	}
	t.Run("avatar upload and clear", func(t *testing.T) {
		s.avatars = profile.NewAvatars(avatarMongo(t, s.db))
		s.rebuild(t)
		const path = "/v1/profile/avatar"
		etag := fmt.Sprintf("%q", fmt.Sprint(p06Me(t, s, browser).Version))
		assertStatus(t, resourceRequest(t, browser, s.origin, "PUT", path, "", etag, uuid.NewString(), "image/png", samplePNG(t, 12)), 200)
		assertStatus(t, resourceRequest(t, browser, s.origin, "GET", path, "", "", "", "", nil), 200)
		etag = fmt.Sprintf("%q", fmt.Sprint(p06Me(t, s, browser).Version))
		assertStatus(t, resourceRequest(t, browser, s.origin, "DELETE", path, "", etag, uuid.NewString(), "", nil), 200)
		assertStatus(t, resourceRequest(t, browser, s.origin, "GET", path, "", "", "", "", nil), 204)
	})
	requestJSON(t, secondDevice, s.origin, "POST", "/v1/platform/logout", "", nil, nil, 204)
	requestJSON(t, secondDevice, s.origin, "GET", "/v1/profile", "", nil, nil, 401)
	t.Log("A09/A10/A14/A16/A17 restricted cross-base session, two bases, actual quick callback, stable alias mapping and current optional time zone")
}
