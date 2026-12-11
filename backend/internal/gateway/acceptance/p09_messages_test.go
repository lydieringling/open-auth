package acceptance_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/platform"
)

func TestP09MessageFilters(t *testing.T) {
	f := newM3Fixture(t)
	cross := p08CrossBase(t, f)
	for range 51 {
		activity, operation, message := uuid.New(), uuid.New(), uuid.New()
		sqlExec(t, f.s.db, `INSERT INTO member_activity (id, operation_id, recipient_id, changes, occurred_at, retain_until)
			VALUES (?,?,?,JSON_ARRAY(JSON_OBJECT('category','identity','action','profile_display_name','result','changed')),
			UTC_TIMESTAMP(6), DATE_ADD(UTC_TIMESTAMP(6), INTERVAL 1 DAY))`, activity[:], operation[:], cross.id[:])
		sqlExec(t, f.s.db, `INSERT INTO platform_message (id, member_activity_id, recipient_id, created_at) VALUES (?,?,?,UTC_TIMESTAMP(6))`,
			message[:], activity[:], cross.id[:])
	}
	origin := f.s.origin
	const filter = "/v1/profile/messages?unread=true&kind=member_change"
	var page platform.Page[platform.Message]
	requestJSON(t, cross.browser, origin, http.MethodGet, filter, "", nil, &page, 200)
	if len(page.Data) != 50 || page.Next == "" {
		t.Fatalf("expected first page of 50 unread changes and a cursor, got %d messages, cursor present = %v", len(page.Data), page.Next != "")
	}
	cursor := "&cursor=" + url.QueryEscape(page.Next)
	page = platform.Page[platform.Message]{}
	requestJSON(t, cross.browser, origin, http.MethodGet, filter+cursor, "", nil, &page, 200)
	if len(page.Data) != 1 || page.Data[0].Kind != "member_change" || page.Next != "" {
		t.Fatalf("expected one remaining personal change, got %+v", page)
	}
	for _, query := range []string{"?unread=true&kind=result" + cursor, "?kind=member_change" + cursor, "?kind=unknown", "?kind="} {
		requestJSON(t, cross.browser, origin, http.MethodGet, "/v1/profile/messages"+query, "", nil, nil, 400)
	}
	requestJSON(t, cross.browser, origin, http.MethodGet, "/v1/profile/messages?kind=approval", "", nil, &page, 200)
	if len(page.Data) != 0 {
		t.Fatal("restricted session saw an approval message")
	}
	requestJSON(t, cross.browser, origin, http.MethodGet, "/v1/management/messages?kind=member_change", "", nil, nil, 403)
}
