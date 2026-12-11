package acceptance_test

import (
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/platform"
)

func TestP09PersonalRequests(t *testing.T) {
	f := newM3Fixture(t)
	member := consolePerson(t, f, f.owner.Base, "P09 Requests")
	const path = "/v1/management/requests/page?view=personal"
	get := func(extra string) platform.Page[platform.RequestView] {
		t.Helper()
		var page platform.Page[platform.RequestView]
		requestJSON(t, member.browser, f.s.origin, "GET", path+extra, "", nil, &page, 200)
		return page
	}
	check := func(filter string, total, pending int) {
		t.Helper()
		seen := map[uuid.UUID]bool{}
		actual := 0
		for cursor := ""; ; {
			page := get(filter + "&cursor=" + cursor)
			if len(page.Data) > 50 || page.Next != "" && len(page.Data) != 50 {
				t.Fatal("unexpected page size")
			}
			for _, r := range page.Data {
				if seen[r.ID] || r.CanDecide || r.Side != "" || !r.IsApplicant {
					t.Fatalf("duplicate or wrong scope: %s", r.ID)
				}
				seen[r.ID] = true
				if r.State == "pending" {
					actual++
				}
			}
			cursor = page.Next
			if cursor == "" {
				break
			}
		}
		var summary platform.WorkbenchSummary
		requestJSON(t, member.browser, f.s.origin, "GET", "/v1/management/summary?scope=personal", "", nil, &summary, 200)
		if len(seen) != total || actual != pending || summary.Counts["requests_pending"] != int64(pending) {
			t.Fatalf("got %d rows, %d pending, summary %v", len(seen), actual, summary.Counts)
		}
	}
	check("", 0, 0)
	id := seedPersonalRequests(t, f, member)
	check("", 151, 1)
	page := get("&state=pending")
	if len(page.Data) != 1 || page.Data[0].ID != id {
		t.Fatal("oldest pending request missing")
	}
	var detail []platform.RequestView
	requestJSON(t, member.browser, f.s.origin, "GET", "/v1/management/requests?view=personal&request_id="+id.String(), "", nil, &detail, 200)
	if len(detail) != 1 || detail[0].ID != id || !detail[0].CanWithdraw {
		t.Fatal("pending request is inaccessible")
	}
	cursor := get("").Next
	for _, extra := range []string{"&cursor=invalid", "&cursor=" + cursor + "&state=pending", "&acting_org_id=" + f.owner.Base.String(), "&actionable=true"} {
		requestJSON(t, member.browser, f.s.origin, "GET", path+extra, "", nil, nil, 400)
	}
	requestJSON(t, f.admin, f.s.origin, "GET", path+"&cursor="+cursor, "", nil, nil, 400)
	sqlExec(t, f.s.db, "UPDATE approval_request SET expires_at=UTC_TIMESTAMP(6) WHERE id=?", id[:])
	check("", 151, 0)
	check("&state=withdrawn", 150, 0)
	check("&state=pending", 0, 0)
	sqlExec(t, f.s.db, `INSERT INTO approval_request (id,kind,subject_id,target_org_id,state,created_at,expires_at)
        WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<151)
        SELECT UUID_TO_BIN(UUID()),'join',?,?,'pending',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)+INTERVAL 1 DAY FROM n`, member.id[:], f.owner.Base[:])
	check("", 302, 151)
	check("&state=pending", 151, 151)
}
