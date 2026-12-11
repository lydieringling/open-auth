package acceptance_test

import (
	"testing"
	"time"
)

func TestP09SessionFacts(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	var sid []byte
	var authenticated time.Time
	err := s.db.QueryRowContext(t.Context(), `SELECT sid,authenticated_at FROM management_session
		WHERE account_id=? AND ended_at IS NULL`, f.owner.ID[:]).Scan(&sid, &authenticated)
	if err != nil {
		t.Fatal(err)
	}
	platformDeadline := time.Now().UTC().Truncate(time.Second).Add(12 * time.Minute)
	centralDeadline := platformDeadline.Add(-4 * time.Minute)
	sqlExec(t, s.db, `UPDATE management_session SET expires_at=? WHERE sid=?`, platformDeadline, sid)
	sqlExec(t, s.db, `UPDATE sso_session SET expires_at=? WHERE sid=?`, centralDeadline, sid)
	me := p06Me(t, s, f.user)
	if !me.SessionExpiresAt.Equal(centralDeadline) || !me.AuthenticatedAt.Equal(authenticated) {
		t.Fatalf("got deadline %s and authentication %s, want %s and %s", me.SessionExpiresAt, me.AuthenticatedAt, centralDeadline, authenticated)
	}
	sqlExec(t, s.db, `UPDATE sso_session SET ended_at=UTC_TIMESTAMP(6) WHERE sid=?`, sid)
	requestJSON(t, f.user, s.origin, "GET", "/v1/management/me", "", nil, nil, 401)
}
