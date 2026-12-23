package acceptance_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/directorypilot"
)

func TestP11SharingExpiry(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	pilot := p06Pilot(t, f, "p11-expiry", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{base}, false, nil)
	if err := pilot.node.SyncDirectory(t.Context()); err != nil {
		t.Fatal(err)
	}
	id := pilot.app.ID
	version := "2"
	for _, mode := range []string{"online", "unstarted", "started", "status_first", "scope_first", "worker_first"} {
		t.Run(mode, func(t *testing.T) {
			fields := []string{"employment_start"}
			policy := map[string]any{"read": fields, "org_ids": []uuid.UUID{base}, "expires_at": time.Now().UTC().Add(time.Hour).Truncate(time.Second), "purpose": "expiry fixture"}
			scopeChange := mode == "scope_first" || mode == "worker_first"
			if scopeChange {
				delete(policy, "org_ids")
				policy["org_root_ids"] = []uuid.UUID{base}
			}
			if mode == "started" || mode == "unstarted" || scopeChange {
				policy["subscribe"] = fields
			}
			input := map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": id, "expected_version": version, "policy": policy}
			if scopeChange {
				var tree application.SharingTree
				requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/query", "", map[string]any{"view": "sharing_tree", "base_id": base, "grant_id": h.leadID, "registration_id": id}, &tree, 200)
				input["tree_version"] = tree.Revision
			}
			var confirm operation.Result
			requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", input, &confirm, 200)
			policy["confirmation_id"] = confirm.ID
			version = f.lifecycle(t, id, "", "configure", version, map[string]any{"streams": map[string]any{"personnel": policy}}, 200).Version
			if mode == "started" || scopeChange {
				startStream(t, f, pilot.app.AppCredential, "personnel")
			}
			var before application.StreamResult
			who := map[string]any{"person_id": f.owner.ID}
			appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/read", who, &before, 200)
			// Advance just this grant past its deadline without waiting on wall time.
			sqlExec(t, f.s.db, "UPDATE stream_policy SET policy=JSON_SET(policy,'$.expires_at','2020-01-01T00:00:00Z') WHERE registration_id=? AND stream='personnel'", id[:])
			status := func() {
				t.Helper()
				var out application.StreamResult
				appCall(t, f.s, pilot.app.AppCredential, "GET", "/streams/personnel/status", nil, &out, 200)
				if out.Ready || out.Authorization != uuid.Nil || out.Epoch != uuid.Nil {
					t.Fatal("expired sharing still present", out)
				}
			}
			if mode == "status_first" {
				status()
			}
			if mode == "scope_first" {
				p06Organization(t, f, base, f.owner.ID, "department", "After expiry before worker")
			}
			for _, want := range []bool{mode != "status_first" && mode != "scope_first", false} {
				if did, err := f.s.platform.Applications.ExpirePersonnelSharing(t.Context()); err != nil || did != want {
					t.Fatalf("expiry worker = %v, %v, want %v", did, err, want)
				}
			}
			if mode == "worker_first" {
				p06Organization(t, f, base, f.owner.ID, "department", "After expiry after worker")
			}
			if scopeChange && count(t, f.s.db, `SELECT COUNT(*) FROM audit_entry WHERE registration_id=? AND action='personnel_sharing_scope'`, id[:]) != 0 {
				t.Fatal("organization change replaced an expired authorization")
			}
			status()
			appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/read", who, nil, 403)
			p08DrainMessages(t, func() (bool, error) { return f.s.platform.MaterializeMemberActivity(t.Context()) })
			var audits, messages, lead, admin int
			err := f.s.db.QueryRow(`SELECT COUNT(DISTINCT a.operation_id), COUNT(p.id),COUNT(IF(m.recipient_id=?,p.id,NULL)),COUNT(IF(s.account_id IS NOT NULL,p.id,NULL))
 FROM audit_entry a LEFT JOIN member_activity m ON m.operation_id=a.operation_id
 LEFT JOIN system_admin s ON s.account_id=m.recipient_id
 LEFT JOIN platform_message p ON p.member_activity_id=m.id AND JSON_CONTAINS(m.changes,JSON_OBJECT('action','personnel_sharing','result','expired'))
 WHERE a.registration_id=? AND a.action='personnel_sharing_expire' AND a.safe_details->>'$.authorization'=?`, h.lead.id[:], id[:], before.Authorization.String()).Scan(&audits, &messages, &lead, &admin)
			if err != nil || audits != 1 || messages != 2 || lead != 1 || admin != 1 {
				t.Fatalf("expiry audits=%d messages=%d lead=%d admin=%d err=%v", audits, messages, lead, admin, err)
			}
		})
	}
}
