package acceptance_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
)

func TestP08ReviewHireDateKeepsActivation(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	base := f.owner.Base
	create := func() operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/accounts", "", map[string]any{
			"acting_org_id": base, "display_name": "P08 R01 pending person", "reason": "Prepare an in-person activation",
		}, &out, 200)
		return out
	}
	issue := func(id uuid.UUID) operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, f.user, s.origin, "POST", memberEndpoint+id.String()+"/credential-actions", "", map[string]any{
			"acting_org_id": base, "purpose": "activate", "channel": "in_person", "identity_verified": true,
			"current_password": f.password, "reason": "Issue the fixture activation",
		}, &out, 200)
		return out
	}
	const date = "2018-06-07"
	edit := func(id uuid.UUID) {
		t.Helper()
		before := p08Member(t, f, f.admin, uuid.Nil, id)
		out := p08HireDate(t, f, f.admin, uuid.Nil, id, date, before.Version, "", 200)
		if out.Version != fmt.Sprint(before.Version+1) {
			t.Fatal("date edit did not advance the optimistic account version")
		}
	}
	user, password := newBrowser(t), testSecret(24)
	checkRedeem := func(action string, status int) {
		t.Helper()
		requestJSON(t, user, s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{
			"action_code": action, "new_password": password,
		}, nil, status)
	}
	checkDate := func(login string) {
		t.Helper()
		loginBrowser(t, user, s.origin, login, password, nil)
		var out profile.View
		requestJSON(t, user, s.origin, "GET", "/v1/profile", "", nil, &out, 200)
		if out.HireDate == nil || *out.HireDate != date {
			t.Fatal("activation did not preserve the edited date")
		}
	}

	person := create()
	issued := issue(person.ID)
	edit(person.ID)
	checkRedeem(issued.Action, 200)
	checkRedeem(issued.Action, 400)
	checkDate(person.Login)

	expiredPerson := create()
	expired := issue(expiredPerson.ID)
	sqlExec(t, s.db, `UPDATE credential_action SET created_at=TIMESTAMPADD(DAY,-2,UTC_TIMESTAMP(6)),
		expires_at=TIMESTAMPADD(DAY,-1,UTC_TIMESTAMP(6)) WHERE id=?`, expired.ID[:])
	edit(expiredPerson.ID)
	checkRedeem(expired.Action, 400)

	replacedPerson := create()
	old, current := issue(replacedPerson.ID), issue(replacedPerson.ID)
	edit(replacedPerson.ID)
	checkRedeem(old.Action, 400)
	checkRedeem(current.Action, 200)
	checkDate(replacedPerson.Login)

	var cross, stale operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/accounts", "", map[string]any{
		"kind": "cross_base", "display_name": "P08 R01 pending cross-base account", "reason": "Check a stale account version",
	}, &cross, 200)
	requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+cross.ID.String()+"/credential-actions", "", map[string]any{
		"purpose": "activate", "channel": "in_person", "identity_verified": true,
		"current_password": f.adminPassword, "reason": "Issue before the login alias change",
	}, &stale, 200)
	requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+cross.ID.String()+"/login-alias", "", map[string]any{
		"login_alias": "p08-r01-alias", "expected_version": fmt.Sprint(p08Member(t, f, f.admin, uuid.Nil, cross.ID).Version),
		"current_password": f.adminPassword, "reason": "Change a login identifier independently",
	}, nil, 200)
	edit(cross.ID)
	checkRedeem(stale.Action, 400)
	t.Log("R01 in-person activation survives a date edit once; expired, replaced and security-stale codes are rejected")
}

func TestP08ReviewApprovalResultSurvivesFreeze(t *testing.T) {
	f := newM3Fixture(t)
	s, base := f.s, f.owner.Base
	source := p06Organization(t, f, base, f.owner.ID, "department", "P08 R02 source")
	target := p06Organization(t, f, base, f.owner.ID, "department", "P08 R02 target")
	member := consolePerson(t, f, source, "P08 R02 transfer member")
	var membership uuid.UUID
	if err := s.db.QueryRow("SELECT id FROM membership WHERE org_id=? AND account_id=?", source[:], member.id[:]).Scan(&membership); err != nil {
		t.Fatal(err)
	}
	var transfer, final operation.Result
	requestJSON(t, member.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]any{
		"kind": "transfer", "target_org_id": target, "old_membership_id": membership, "reason": "Review transfer delivery",
	}, &transfer, 200)
	path := "/v1/management/requests/" + transfer.ID.String() + "/decisions"
	requestJSON(t, f.user, s.origin, "POST", path, "", map[string]any{
		"acting_org_id": source, "side": "source", "decision": "approve", "expected_version": "1", "reason": "Approve the first side",
	}, nil, 200)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeNotification(t.Context()) })
	decision := map[string]any{
		"acting_org_id": target, "side": "target", "decision": "approve", "expected_version": "2", "reason": "Approve the final side",
	}
	requestJSON(t, f.user, s.origin, "POST", path, "p08-r02-decision", decision, &final, 200)
	if final.State != "approved" || count(t, s.db, "SELECT COUNT(*) FROM platform_notification_event WHERE operation_id=? AND delivered_at IS NULL", final.Operation[:]) != 1 {
		t.Fatal("expected a committed result waiting for inbox delivery")
	}
	toggleFreeze := func(frozen bool) operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+member.id.String()+"/status", "", map[string]any{
			"frozen": frozen, "state": "active", "expected_version": fmt.Sprint(p08Member(t, f, f.admin, uuid.Nil, member.id).Version),
			"reason": "Review the freeze and delivery ordering",
		}, &out, 200)
		return out
	}
	frozen := toggleFreeze(true)
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, nil, 401)
	requestJSON(t, member.browser, s.origin, "GET", personalAudit, "", nil, nil, 401)

	var replay operation.Result
	requestJSON(t, f.user, s.origin, "POST", path, "p08-r02-decision", decision, &replay, 200)
	if replay.Operation != final.Operation {
		t.Fatal("final decision produced a new operation on retry")
	}
	s.rebuild(t)
	var workers sync.WaitGroup
	for range 6 {
		workers.Go(func() {
			if _, err := s.platform.MaterializeNotification(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeNotification(t.Context()) })
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	if count(t, s.db, "SELECT COUNT(*) FROM platform_notification_event WHERE operation_id=? AND delivered_at IS NOT NULL", final.Operation[:]) != 1 {
		t.Fatal("the committed result was not processed while frozen")
	}
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, nil, 401)
	if count(t, s.db, `SELECT COUNT(*) FROM platform_message m JOIN member_activity a ON a.id=m.member_activity_id
		WHERE a.operation_id=?`, frozen.Operation[:]) != 0 {
		t.Fatal("the freeze itself created an inbox entry")
	}
	toggleFreeze(false)
	loginBrowser(t, member.browser, s.origin, member.Login, member.Password, nil)
	var inbox platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	activity := p08Activity(t, f, final.Operation, member.id)
	var matches int
	for _, message := range inbox.Data {
		if message.Activity == nil || *message.Activity != activity {
			continue
		}
		matches++
		if message.Kind != "result" || message.Request != transfer.ID || message.ResultState != "approved" || message.ReadAt != nil {
			t.Fatal("thawed member received an unexpected result message")
		}
		summary := map[string]bool{}
		for _, change := range message.Changes {
			summary[change.Action+"/"+change.Result] = true
		}
		for _, fact := range []string{"decide_request/approved", "change_membership/left", "change_membership/joined"} {
			if !summary[fact] {
				t.Errorf("missing %s in the delivered result", fact)
			}
		}
	}
	if matches != 1 {
		t.Fatalf("thawed member received %d messages for the final decision, want 1", matches)
	}
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, nil, 200)
	t.Log("R02 frozen recipient gets one approved result and personal summary after thaw, with gates and concurrent retry verified")
}

func TestP08ReviewSameNameRegistrations(t *testing.T) {
	f := newM3Fixture(t)
	s, base := f.s, f.owner.Base
	dept := p06Organization(t, f, base, f.owner.ID, "department", "P08 R03 department")
	member := consolePerson(t, f, dept, "P08 R03 permission member")
	keys := []string{"p08-review-first", "p08-review-second"}
	const label = "P08 R03 shared display name"
	regs := p08SameNameApps(t, f, label, keys...)
	var apps []application.PersonalApplication
	requestJSON(t, member.browser, s.origin, "GET", "/v1/management/me/applications", "", nil, &apps, 200)
	if len(apps) != 0 {
		t.Fatal("the employee unexpectedly had either registration before joining the base")
	}
	input := map[string]any{"acting_org_id": base, "account_id": member.id, "reason": "Grant access through a single membership"}
	var changed, replay operation.Result
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/memberships", "p08-r03-membership", input, &changed, 200)
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/memberships", "p08-r03-membership", input, &replay, 200)
	if changed.Operation != replay.Operation || count(t, s.db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND recipient_id=?", changed.Operation[:], member.id[:]) != 1 {
		t.Fatal("the membership did not preserve one idempotent personal audit record")
	}
	requestJSON(t, member.browser, s.origin, "GET", "/v1/management/me/applications", "", nil, &apps, 200)
	want := map[uuid.UUID]bool{regs[0].ID: true, regs[1].ID: true}
	if len(apps) != len(want) {
		t.Fatal("the employee did not gain access to both registrations")
	}
	for _, app := range apps {
		if !want[app.ID] || !app.Available || app.Name != label {
			t.Fatal("unexpected registration or status in the employee's application list")
		}
	}
	appUser := f
	appUser.user = member.browser
	for i, registration := range regs {
		appUser.admit(t, registration, keys[i])
	}

	type permissionChange struct {
		Action, Result, Label string
		Registration          uuid.UUID `json:"registration_id"`
	}
	checkChanges := func(changes []permissionChange) {
		t.Helper()
		seen := map[uuid.UUID]bool{}
		for _, change := range changes {
			if change.Action != "application_grant" {
				continue
			}
			if change.Label != label || change.Result != "access_granted" || !want[change.Registration] || seen[change.Registration] {
				t.Fatalf("unexpected or repeated registration in grant changes: %+v", change)
			}
			seen[change.Registration] = true
		}
		if !seen[regs[0].ID] || !seen[regs[1].ID] {
			t.Fatalf("grant changes do not identify both accessible registrations: %+v", changes)
		}
	}
	activity := p08Activity(t, f, changed.Operation, member.id)
	var audited struct{ Changes []permissionChange }
	requestJSON(t, member.browser, s.origin, "GET", personalAudit+"/"+activity.String(), "", nil, &audited, 200)
	checkChanges(audited.Changes)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	var inbox platform.Page[struct {
		Activity uuid.UUID `json:"activity_id"`
		Changes  []permissionChange
	}]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	if len(inbox.Data) != 1 || inbox.Data[0].Activity != activity {
		t.Fatal("expected one inbox message linked to the audit record")
	}
	checkChanges(inbox.Data[0].Changes)
	t.Log("R03 same-name registrations are independently admitted, and both stable IDs survive in one inbox item and audit record")
}

func p08SameNameApps(t *testing.T, f m3Fixture, label string, keys ...string) []operation.Result {
	t.Helper()
	var regs []operation.Result
	for _, key := range keys {
		reg := f.register(t, key)
		f.lifecycle(t, reg.ID, "", "configure", "1", map[string]any{"name": label}, 200)
		regs = append(regs, reg)
	}
	return regs
}
