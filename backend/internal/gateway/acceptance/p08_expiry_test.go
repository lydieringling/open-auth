package acceptance_test

import (
	"sync"
	"testing"

	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
)

func TestP08NaturalApprovalExpiration(t *testing.T) {
	f := newM3Fixture(t)
	s, base := f.s, f.owner.Base
	member := consolePerson(t, f, base, "P08 member awaiting review")
	target := p06Organization(t, f, base, f.owner.ID, "department", "P08 expiry target")
	later := p06Organization(t, f, base, f.owner.ID, "department", "P08 unexpired target")
	makeRequest := func(org string) operation.Result {
		t.Helper()
		var result operation.Result
		requestJSON(t, member.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]string{
			"kind": "join", "target_org_id": org, "reason": "Verify automatic expiration",
		}, &result, 200)
		return result
	}
	expiring, pending := makeRequest(target.String()), makeRequest(later.String())
	sqlExec(t, s.db, `UPDATE approval_request SET created_at=TIMESTAMPADD(DAY,-8,UTC_TIMESTAMP(6)),
		expires_at=TIMESTAMPADD(DAY,-1,UTC_TIMESTAMP(6)) WHERE id=?`, expiring.ID[:])

	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			if _, err := s.platform.ExpireApproval(t.Context()); err != nil {
				t.Errorf("expire approval: %v", err)
			}
		})
	}
	workers.Wait()
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeNotification(t.Context()) })
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })

	if count(t, s.db, "SELECT COUNT(*) FROM approval_request WHERE id=? AND state='expired' AND version=2 AND resolved_at IS NOT NULL", expiring.ID[:]) != 1 ||
		count(t, s.db, "SELECT COUNT(*) FROM approval_request WHERE id=? AND state='pending' AND version=1", pending.ID[:]) != 1 ||
		count(t, s.db, "SELECT COUNT(*) FROM approval_step WHERE request_id=? AND decision IS NOT NULL", expiring.ID[:]) != 0 {
		t.Fatal("automatic expiry must resolve only the elapsed request without writing a decision")
	}

	var inbox platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	matches := 0
	for _, message := range inbox.Data {
		if message.Request != expiring.ID {
			continue
		}
		matches++
		if message.Kind != "result" || message.ResultState != "expired" || message.Activity == nil {
			t.Fatalf("unexpected expiry result: %+v", message)
		}
		var audit platform.MemberAuditEntry
		requestJSON(t, member.browser, s.origin, "GET", personalAudit+"/"+message.Activity.String(), "", nil, &audit, 200)
		if audit.Actor != nil || audit.Approval == nil || *audit.Approval != expiring.ID ||
			len(audit.Changes) != 1 || audit.Changes[0].Action != "approval_expired" || audit.Changes[0].Result != "expired" {
			t.Fatalf("expiry audit did not describe a platform action: %+v", audit)
		}
	}
	if matches != 1 || count(t, s.db, `SELECT COUNT(*) FROM mail_delivery m JOIN platform_notification_event e ON e.operation_id=m.operation_id
		WHERE e.request_id=? AND e.result_state='expired'`, expiring.ID[:]) != 0 {
		t.Fatal("an elapsed request should send one result message and no formal mail")
	}
}
