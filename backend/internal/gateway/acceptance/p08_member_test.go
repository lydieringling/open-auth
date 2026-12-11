package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
)

const memberEndpoint = "/v1/management/accounts/"
const personalAudit = "/v1/profile/audit"
const personalMessages = "/v1/profile/messages"

func p08Member(t *testing.T, f m3Fixture, who *http.Client, org, id uuid.UUID) platform.MemberDetail {
	t.Helper()
	var out platform.MemberDetail
	requestJSON(t, who, f.s.origin, "GET", memberEndpoint+id.String()+"?acting_org_id="+org.String(), "", nil, &out, 200)
	return out
}

func p08HireDate(t *testing.T, f m3Fixture, who *http.Client, org, id uuid.UUID, date any, version uint64, key string, status int) operation.Result {
	t.Helper()
	var out operation.Result
	requestJSON(t, who, f.s.origin, "POST", memberEndpoint+id.String()+"/hire-date", key, map[string]any{
		"acting_org_id": org, "hire_date": date, "expected_version": fmt.Sprint(version), "reason": "Generated P08 audit reason",
	}, &out, status)
	return out
}

func p08CrossBase(t *testing.T, f m3Fixture) consoleIdentity {
	t.Helper()
	var cross operation.Result
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/management/accounts", "", map[string]string{
		"kind": "cross_base", "display_name": "P08 Cross-base", "reason": "Create isolated cross-base account",
	}, &cross, 200)
	user := newBrowser(t)
	password := setManagedPassword(t, f, user, cross.ID, "activate")
	loginBrowser(t, user, f.s.origin, cross.Login, password, nil)
	return consoleIdentity{Login: cross.Login, Password: password, id: cross.ID, browser: user}
}

func p08DrainMessages(t *testing.T, step func() (bool, error)) {
	t.Helper()
	for {
		worked, err := step()
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			return
		}
	}
}

func p08Activity(t *testing.T, f m3Fixture, op, person uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.s.db.QueryRow("SELECT id FROM member_activity WHERE operation_id=? AND recipient_id=?", op[:], person[:]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestP08HireDateAndPersonalAudit(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	manager := consolePerson(t, f, f.owner.Base, "P08 Department manager")
	dept := p06Organization(t, f, f.owner.Base, manager.id, "department", "P08 Department")
	member := consolePerson(t, f, dept, "P08 Date member")
	peer := consolePerson(t, f, f.owner.Base, "P08 Unrelated member")
	cross := p08CrossBase(t, f)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	const custom = "2020-02-29"
	getProfile := func(who *http.Client) profile.View {
		t.Helper()
		var out profile.View
		requestJSON(t, who, s.origin, "GET", "/v1/profile", "", nil, &out, 200)
		return out
	}
	var today string
	if err := s.db.QueryRow(`SELECT CAST(DATE(TIMESTAMPADD(HOUR,8,created_at)) AS CHAR) FROM account WHERE id=?`, member.id[:]).Scan(&today); err != nil {
		t.Fatal(err)
	}
	if date := getProfile(member.browser).HireDate; date == nil || *date != today || getProfile(f.admin).HireDate != nil || getProfile(cross.browser).HireDate != nil {
		t.Fatal("account creation or exemptions did not produce the expected dates")
	}
	version := p08Member(t, f, manager.browser, dept, member.id).Version
	p08HireDate(t, f, member.browser, dept, member.id, custom, version, "", 403)
	p08HireDate(t, f, f.user, f.owner.Base, member.id, custom, version, "", 403)
	p08HireDate(t, f, manager.browser, dept, member.id, "2026-02-30", version, "", 400)
	p08HireDate(t, f, manager.browser, dept, member.id, nil, version, "", 400)
	first := p08HireDate(t, f, manager.browser, dept, member.id, custom, version, "p08-change-date", 200)
	second := p08HireDate(t, f, manager.browser, dept, member.id, custom, version, "p08-change-date", 200)
	if first.Operation != second.Operation || count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE operation_id=? AND action='change_hire_date'
		AND safe_details->>'$.before'=? AND safe_details->>'$.after'=?`, first.Operation[:], today, custom) != 1 {
		t.Fatal("date receipt and audit were not idempotent")
	}
	p08HireDate(t, f, manager.browser, dept, member.id, "2019-07-03", version, "", 409)
	unchanged := p08HireDate(t, f, manager.browser, dept, member.id, custom, version+1, "", 200)
	if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=?", unchanged.Operation[:]) != 0 {
		t.Fatal("unchanged date enqueued a notification")
	}
	var page platform.MembersPage
	requestJSON(t, manager.browser, s.origin, "GET", "/v1/management/accounts?acting_org_id="+dept.String()+"&hire_from="+custom+"&hire_to="+custom, "", nil, &page, 200)
	if len(page.Data) != 1 || page.Data[0].ID != member.id || *page.Data[0].HireDate != custom {
		t.Fatalf("filtered list did not return the one authorized matching member: %+v", page)
	}
	requestJSON(t, member.browser, s.origin, "PATCH", "/v1/profile/time-zone", "", map[string]string{
		"time_zone": "America/Los_Angeles", "expected_version": fmt.Sprint(version + 1),
	}, nil, 200)
	if date := getProfile(member.browser).HireDate; date == nil || *date != custom {
		t.Fatal("changing the account time zone shifted a pure date")
	}

	activity := p08Activity(t, f, first.Operation, member.id)
	if worked, err := s.platform.MaterializeMemberActivity(t.Context()); err != nil || !worked {
		t.Fatalf("materialize the committed member event: worked=%v, %v", worked, err)
	}
	var messages platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages+"?unread=true", "", nil, &messages, 200)
	if len(messages.Data) != 1 || messages.Data[0].Activity == nil || *messages.Data[0].Activity != activity || messages.Data[0].ReadAt != nil {
		t.Fatalf("unexpected unread activity for the existing session: %+v", messages)
	}
	var delay int64
	if err := s.db.QueryRow("SELECT TIMESTAMPDIFF(MICROSECOND,occurred_at,delivered_at) FROM member_activity WHERE id=?", activity[:]).Scan(&delay); err != nil || delay < 0 || delay > 5_000_000 {
		t.Fatalf("commit-to-inbox interval outside the local fixture bound: %d microseconds, %v", delay, err)
	}
	var audit platform.MemberAuditEntry
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, &audit, 200)
	if audit.Actor == nil || *audit.Actor != manager.id || audit.Org == nil || *audit.Org != dept || len(audit.Changes) != 1 || *audit.Changes[0].After != custom {
		t.Fatalf("personal detail did not capture date change and acting organization: %+v", audit)
	}
	encoded, _ := json.Marshal(audit)
	if strings.Contains(string(encoded), "Generated P08 audit reason") {
		t.Fatal("management reason was exposed in personal audit")
	}
	var auditPage platform.Page[platform.MemberAuditEntry]
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"?limit=1&category=identity", "", nil, &auditPage, 200)
	if auditPage.Next == "" {
		t.Fatal("personal audit did not produce a bounded page")
	}
	requestJSON(t, peer.browser, s.origin, "GET", personalAudit+"?limit=1&category=identity&cursor="+url.QueryEscape(auditPage.Next), "", nil, nil, 400)
	requestJSON(t, peer.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, nil, 404)
	requestJSON(t, peer.browser, s.origin, "GET", personalMessages+"/"+messages.Data[0].ID.String(), "", nil, nil, 404)
	requestJSON(t, member.browser, s.origin, "GET", "/v1/management/audit/export", "", nil, nil, 403)
	requestJSON(t, newBrowser(t), s.origin, "GET", personalAudit, "", nil, nil, 401)
	requestJSON(t, cross.browser, s.origin, "GET", "/v1/management/messages", "", nil, nil, 403)
	requestJSON(t, cross.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, nil, 404)
	for i := range 50 {
		id, membership := uuid.New(), uuid.New()
		sqlExec(t, s.db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at,hire_date)
			VALUES (?,?,?,?,'pending',UTC_TIMESTAMP(6),?)`, id[:], f.owner.Base[:], fmt.Sprintf("p08-page-%d", i), "P08 additional pending employee", custom)
		sqlExec(t, s.db, "INSERT INTO membership (id,account_id,org_id,started_at) VALUES (?,?,?,UTC_TIMESTAMP(6))", membership[:], id[:], dept[:])
	}
	filter := "/v1/management/accounts?acting_org_id=" + dept.String() + "&hire_from=" + custom + "&hire_to=" + custom
	requestJSON(t, manager.browser, s.origin, "GET", filter, "", nil, &page, 200)
	if len(page.Data) != 50 || page.Next == "" {
		t.Fatal("date-filtered list did not produce a bounded page")
	}
	queryCursor := "&cursor=" + url.QueryEscape(page.Next)
	requestJSON(t, manager.browser, s.origin, "GET", filter+queryCursor, "", nil, &page, 200)
	if len(page.Data) != 1 || page.Data[0].HireDate == nil || *page.Data[0].HireDate != custom {
		t.Fatal("the filtered cursor did not stay within the authorized date range")
	}
	requestJSON(t, manager.browser, s.origin, "GET", strings.Replace(filter, "hire_from="+custom, "hire_from=2020-02-01", 1)+queryCursor, "", nil, nil, 400)
	t.Logf("A01/A02/A05/A08 standard and exempt dates, scope and replay verified; healthy commit-to-inbox interval %.1f ms", float64(delay)/1000)
}

func TestP08ReliableMemberInbox(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	peer := consolePerson(t, f, f.owner.Base, "P08 inbox recovery")
	version := p08Member(t, f, f.admin, uuid.Nil, peer.id).Version
	sqlExec(t, s.db, `CREATE TRIGGER p08_abort_member BEFORE INSERT ON member_activity FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='isolated rollback'`)
	p08HireDate(t, f, f.admin, uuid.Nil, peer.id, "2022-04-03", version, "p08-inbox-retry", 503)
	sqlExec(t, s.db, "DROP TRIGGER p08_abort_member")
	if current := p08Member(t, f, f.admin, uuid.Nil, peer.id); current.Version != version {
		t.Fatal("failed outbox write did not roll back the account change")
	}
	out := p08HireDate(t, f, f.admin, uuid.Nil, peer.id, "2022-04-03", version, "p08-inbox-retry", 200)
	activity := p08Activity(t, f, out.Operation, peer.id)
	sqlExec(t, s.db, `CREATE TRIGGER p08_abort_inbox BEFORE INSERT ON platform_message FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='isolated delivery failure'`)
	if _, err := s.platform.MaterializeMemberActivity(t.Context()); err == nil {
		t.Fatal("expected materialization to fail")
	}
	if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE id=? AND delivered_at IS NULL", activity[:]) != 1 {
		t.Fatal("failed materialization lost the pending event")
	}
	sqlExec(t, s.db, "DROP TRIGGER p08_abort_inbox")
	sqlExec(t, s.db, "UPDATE member_activity SET next_attempt_at=UTC_TIMESTAMP(6) WHERE id=?", activity[:])
	s.rebuild(t)
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			if _, err := s.platform.MaterializeMemberActivity(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if count(t, s.db, "SELECT COUNT(*) FROM platform_message WHERE member_activity_id=?", activity[:]) != 1 {
		t.Fatal("concurrent workers failed to materialize exactly one message")
	}
	var inbox platform.Page[platform.Message]
	requestJSON(t, peer.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	if len(inbox.Data) != 1 || inbox.Data[0].ReadAt != nil {
		t.Fatal("pending event was not visible as unread in the existing session after recovery")
	}
	sqlExec(t, s.db, "UPDATE member_activity SET retain_until=TIMESTAMPADD(SECOND,-1,UTC_TIMESTAMP(6)) WHERE id=?", activity[:])
	requestJSON(t, peer.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, nil, 404)
	requestJSON(t, peer.browser, s.origin, "GET", personalMessages+"/"+inbox.Data[0].ID.String(), "", nil, nil, 404)
	t.Log("A04/A05/A08 write rollback, worker restart, concurrent materialization and retention gate")
}

func TestP08AffectedMembers(t *testing.T) {
	f := newM3Fixture(t)
	s, base := f.s, f.owner.Base
	dept := p06Organization(t, f, base, f.owner.ID, "department", "P08 source department")
	target := p06Organization(t, f, base, f.owner.ID, "department", "P08 target department")
	group := p06Organization(t, f, dept, f.owner.ID, "group", "P08 work group")
	member := consolePerson(t, f, dept, "P08 Affected employee")
	peer := consolePerson(t, f, target, "P08 Unaffected employee")
	groupPeer := consolePerson(t, f, group, "P08 Employee affected by group only")
	p06Member(t, f, group, member.id)
	var membership, root uuid.UUID
	if err := s.db.QueryRow("SELECT id FROM membership WHERE org_id=? AND account_id=?", dept[:], member.id[:]).Scan(&membership); err != nil {
		t.Fatal(err)
	}
	app := f.register(t, "p08-permissions")
	if err := s.db.QueryRow("SELECT id FROM grant_source WHERE registration_id=? AND kind='root_distribution'", app.ID[:]).Scan(&root); err != nil {
		t.Fatal(err)
	}
	grant := func(org, target, upstream, membership uuid.UUID, kind string) operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/grants", "", map[string]any{
			"acting_org_id": org, "target_org_id": target, "registration_id": app.ID, "upstream_id": upstream,
			"membership_id": membership, "kind": kind, "reason": "Test independent P08 permission sources",
		}, &out, 200)
		return out
	}
	assertChange := func(op, id uuid.UUID, action, result string) {
		t.Helper()
		if count(t, s.db, `SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND recipient_id=?
			AND JSON_CONTAINS(changes,JSON_OBJECT('action',?,'result',?))`, op[:], id[:], action, result) != 1 {
			t.Fatalf("missing %s (%s) in the committed personal record", action, result)
		}
	}
	branch := grant(base, dept, root, uuid.Nil, "distribution")
	direct := grant(dept, dept, branch.ID, membership, "member_use")
	assertChange(direct.Operation, member.id, "application_grant", "access_granted")
	workGroup := grant(base, group, root, uuid.Nil, "org_use")
	assertChange(workGroup.Operation, member.id, "application_grant", "source_added_retained")
	assertChange(workGroup.Operation, groupPeer.id, "application_grant", "access_granted")
	if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND recipient_id=?", workGroup.Operation[:], peer.id[:]) != 0 {
		t.Fatal("outside member was notified of the work group grant")
	}
	var revoke operation.Result
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/grants/"+workGroup.ID.String()+"/revoke", "", map[string]any{
		"acting_org_id": base, "reason": "Revoke only the shared work group source",
	}, &revoke, 200)
	assertChange(revoke.Operation, member.id, "application_grant", "source_removed_retained")
	assertChange(revoke.Operation, groupPeer.id, "application_grant", "access_revoked")

	var position, assigned operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/organizations/"+base.String()+"/positions", "", map[string]any{
		"code": "P08-FIXTURE", "name": "P08 Label", "enabled": true, "reason": "Generated position",
	}, &position, 200)
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/memberships/"+membership.String()+"/position", "", map[string]any{
		"acting_org_id": dept, "position_id": position.ID, "expected_version": "1", "reason": "Assign generated position",
	}, &assigned, 200)
	assertChange(assigned.Operation, member.id, "membership_position", "changed")
	var duty operation.Result
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/duties", "", map[string]any{
		"acting_org_id": dept, "organization_id": group, "candidate_id": member.id, "reason": "Assign generated work group duty",
	}, &duty, 200)
	assertChange(duty.Operation, member.id, "change_duty", "assigned")
	var dutyID uuid.UUID
	if err := s.db.QueryRow("SELECT id FROM admin_duty WHERE org_id=? AND account_id=? AND live_slot=1", group[:], member.id[:]).Scan(&dutyID); err != nil {
		t.Fatal(err)
	}
	detail := p08Member(t, f, f.admin, uuid.Nil, member.id)
	if !detail.HireDateExempt || detail.HireDate == nil {
		t.Fatal("the employee with management duties must have a default before an explicit clearing")
	}
	p08HireDate(t, f, f.user, dept, member.id, nil, detail.Version, "", 200)
	reset := func() operation.Result {
		t.Helper()
		var issued operation.Result
		requestJSON(t, f.user, s.origin, "POST", memberEndpoint+member.id.String()+"/credential-actions", "", map[string]any{
			"acting_org_id": dept, "purpose": "reset", "channel": "in_person", "identity_verified": true, "current_password": f.password, "reason": "Generated reset",
		}, &issued, 200)
		assertChange(issued.Operation, member.id, "issue_reset", "issued")
		return issued
	}
	beforeRestore := reset()
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/duties", "", map[string]any{
		"acting_org_id": dept, "organization_id": group, "remove_duty_id": dutyID, "reason": "Remove the last exempting duty",
	}, &duty, 200)
	assertChange(duty.Operation, member.id, "change_duty", "removed")
	assertChange(duty.Operation, member.id, "change_hire_date", "defaulted")
	if now := p08Member(t, f, f.admin, uuid.Nil, member.id); now.HireDateExempt || now.HireDate == nil || *now.HireDate != *detail.HireDate {
		t.Fatal("person leaving exemption did not recover the original default")
	}
	requestJSON(t, member.browser, s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{
		"action_code": beforeRestore.Action, "new_password": testSecret(24),
	}, nil, 200)

	expiring := reset()
	sqlExec(t, s.db, `UPDATE credential_action SET created_at=TIMESTAMPADD(MINUTE,-31,UTC_TIMESTAMP(6)),expires_at=TIMESTAMPADD(MINUTE,-1,UTC_TIMESTAMP(6)) WHERE id=?`, expiring.ID[:])
	if done, err := s.platform.Credentials.ReportMemberOutcome(t.Context()); err != nil || !done {
		t.Fatalf("controlled expiry not recorded: %v", err)
	}
	assertChange(expiring.ID, member.id, "issue_reset", "expired")
	issued := reset()
	var redeemed operation.Result
	member.Password = testSecret(24)
	requestJSON(t, member.browser, s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{
		"action_code": issued.Action, "new_password": member.Password,
	}, &redeemed, 200)
	assertChange(redeemed.Operation, member.id, "redeem_reset", "completed")
	loginBrowser(t, member.browser, s.origin, member.Login, member.Password, nil)

	var transfer, decision operation.Result
	requestJSON(t, member.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]any{
		"kind": "transfer", "target_org_id": target, "old_membership_id": membership, "reason": "P08 transfer fixture",
	}, &transfer, 200)
	assertChange(transfer.Operation, member.id, "request_membership", "pending")
	for i, side := range []string{"source", "target"} {
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/requests/"+transfer.ID.String()+"/decisions", "", map[string]any{
			"acting_org_id": []uuid.UUID{dept, target}[i], "side": side, "decision": "approve", "expected_version": fmt.Sprint(i + 1), "reason": "Approve P08 fixture",
		}, &decision, 200)
		assertChange(decision.Operation, member.id, "decide_request", []string{"pending", "approved"}[i])
	}
	assertChange(decision.Operation, member.id, "change_membership", "left")
	assertChange(decision.Operation, member.id, "application_grant", "access_revoked")
	if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND next_attempt_at IS NOT NULL", decision.Operation[:]) != 0 {
		t.Fatal("approval should deliver its existing result message once")
	}
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeNotification(t.Context()) })
	if count(t, s.db, `SELECT COUNT(*) FROM platform_message m JOIN platform_notification_event e ON e.id=m.event_id
		WHERE e.request_id=? AND e.result_state='approved' AND m.recipient_id=?`, transfer.ID[:], member.id[:]) != 1 {
		t.Fatal("expected exactly one final approval result for the member")
	}
	var approvalInbox platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &approvalInbox, 200)
	decisionActivity := p08Activity(t, f, decision.Operation, member.id)
	var compact bool
	for _, message := range approvalInbox.Data {
		if message.Request == transfer.ID && message.ResultState == "approved" && message.Activity != nil && *message.Activity == decisionActivity {
			for _, change := range message.Changes {
				compact = compact || change.Action == "application_grant" && change.Result == "access_revoked"
			}
		}
	}
	if !compact {
		t.Fatal("final approval message did not include the same operation's effective permission change")
	}
	var status operation.Result
	for _, frozen := range []bool{true, false} {
		detail = p08Member(t, f, f.admin, uuid.Nil, member.id)
		requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+member.id.String()+"/status", "", map[string]any{
			"frozen": frozen, "state": "active", "expected_version": fmt.Sprint(detail.Version), "reason": "P08 freeze exception fixture",
		}, &status, 200)
		assertChange(status.Operation, member.id, "change_account_status", "changed")
		if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND (next_attempt_at IS NULL)=?", status.Operation[:], frozen) != 1 {
			t.Fatal("only unfreezing should queue a member notice")
		}
		if frozen {
			requestJSON(t, member.browser, s.origin, "GET", personalAudit, "", nil, nil, 401)
		}
	}
	loginBrowser(t, member.browser, s.origin, member.Login, member.Password, nil)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	activity := p08Activity(t, f, assigned.Operation, member.id)
	var id uuid.UUID
	if err := s.db.QueryRow("SELECT id FROM platform_message WHERE member_activity_id=?", activity[:]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	requestJSON(t, member.browser, s.origin, "GET", personalMessages+"/"+id.String(), "", nil, nil, 200)
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, nil, 200)
	requestJSON(t, f.user, s.origin, "GET", "/v1/management/audit?acting_org_id="+dept.String(), "", nil, nil, 200)
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"?from="+url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339))+"&category=approval", "", nil, nil, 200)
	t.Log("A04/A06/A07 actual grant-source differences, credential outcomes, single approval result, global freeze exception and access after transfer and thaw")
}

func TestP08AccountRecoveryNotices(t *testing.T) {
	f := newM3Fixture(t)
	s, base := f.s, f.owner.Base
	member := consolePerson(t, f, base, "P08 account recovery recipient")
	path := memberEndpoint + member.id.String() + "/status"
	steps := []struct {
		name, state, after string
		frozen, notify     bool
	}{
		{"freeze", "active", "frozen", true, false},
		{"unfreeze", "active", "active", false, true},
		{"disable", "disabled", "disabled", false, false},
		{"re-enable", "active", "active", false, true},
		{"no-change", "active", "active", false, false},
		{"freeze-and-disable", "disabled", "disabled_frozen", true, false},
		{"unfreeze-while-disabled", "disabled", "disabled", false, true},
		{"enable-and-freeze", "active", "frozen", true, false},
		{"disable-and-unfreeze", "disabled", "disabled", false, false},
		{"freeze-while-disabled", "disabled", "disabled_frozen", true, false},
		{"enable-while-frozen", "active", "frozen", true, true},
		{"disable-while-frozen", "disabled", "disabled_frozen", true, false},
		{"enable-and-unfreeze", "active", "active", false, true},
	}
	type transition struct {
		before, after string
		notify        bool
	}
	expected := map[uuid.UUID]transition{}
	before, noticeCount := "active", 0
	for _, step := range steps {
		version := p08Member(t, f, f.user, base, member.id).Version
		body := map[string]any{"acting_org_id": base, "state": step.state, "frozen": step.frozen,
			"expected_version": fmt.Sprint(version), "reason": "Generated P08 recovery: " + step.name}
		key := "p08-status-" + step.name
		var status operation.Result
		requestJSON(t, f.user, s.origin, "POST", path, key, body, &status, 200)
		if step.after == before {
			if count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=?", status.Operation[:]) != 0 {
				t.Fatal("a no-op left a personal activity")
			}
			continue
		}
		id := p08Activity(t, f, status.Operation, member.id)
		expected[id] = transition{before, step.after, step.notify}
		if step.notify {
			var replay operation.Result
			requestJSON(t, f.user, s.origin, "POST", path, key, body, &replay, 200)
			if replay.Operation != status.Operation {
				t.Fatalf("%s: retry produced a different operation", step.name)
			}
			noticeCount++
			if step.after != "active" {
				p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
				requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, nil, 401)
			}
		}
		if before == "active" {
			requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, nil, 401)
		}
		if step.after == "active" {
			loginBrowser(t, member.browser, s.origin, member.Login, member.Password, nil)
		}
		before = step.after
	}

	s.rebuild(t)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	assertSummary := func(id uuid.UUID, changes []memberactivity.Change) {
		t.Helper()
		want, known := expected[id]
		if !known || len(changes) != 1 {
			t.Fatalf("unexpected state activity %s: %+v", id, changes)
		}
		change := changes[0]
		if change.Category != "status" || change.Action != "change_account_status" || change.Result != "changed" ||
			change.Before == nil || *change.Before != want.before || change.After == nil || *change.After != want.after {
			t.Fatalf("expected %s -> %s in %s, got %+v", want.before, want.after, id, change)
		}
	}
	var audit platform.Page[platform.MemberAuditEntry]
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"?category=status", "", nil, &audit, 200)
	if len(audit.Data) != len(expected) {
		t.Fatalf("got %d state audit entries, want %d", len(audit.Data), len(expected))
	}
	for _, entry := range audit.Data {
		assertSummary(entry.ID, entry.Changes)
	}
	var inbox platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	if len(inbox.Data) != noticeCount {
		t.Fatalf("got %d recovery notices, want %d", len(inbox.Data), noticeCount)
	}
	seen := map[uuid.UUID]bool{}
	for _, message := range inbox.Data {
		if message.Kind != "member_change" || message.Activity == nil || message.ReadAt != nil ||
			!expected[*message.Activity].notify || seen[*message.Activity] {
			t.Fatalf("unexpected or duplicate recovery notice: %+v", message)
		}
		seen[*message.Activity] = true
		assertSummary(*message.Activity, message.Changes)
		requestJSON(t, f.user, s.origin, "GET", personalMessages+"/"+message.ID.String(), "", nil, nil, 404)
	}
	t.Log("P08 account recovery notices and audit verified for unfreeze, re-enable, combined updates and replay")
}
