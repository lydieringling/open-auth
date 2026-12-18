package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/profile"
)

// Optional cross-repository test. The only consumer is the separately built
// Worklane binary. The test queries its dedicated PostgreSQL database read-only.
type worklane struct {
	t       *testing.T
	f       m3Fixture
	app     operation.Result
	managed bool
}

func (w worklane) command(once bool) (*exec.Cmd, context.CancelFunc) {
	t := w.t
	timeout := 40 * time.Second
	if !once {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Getenv("WORKLANE_SYNC_BIN"))
	if once {
		cmd.Args = append(cmd.Args, "-once")
	}
	if w.managed {
		cmd.Args = append(cmd.Args, "-managed")
	}
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "APP_ENV=test", "APP_CONFIG_FILE=config.toml", "APP_ENV_FILE=", "DATABASE_URL="+os.Getenv("WORKLANE_TEST_DSN"),
		"OPEN_AUTH_ENABLED=true", "OPEN_AUTH_REGISTRATION_ID="+w.app.ID.String(), "OPEN_AUTH_ISSUER="+w.f.s.origin, "OPEN_AUTH_APPLICATION_CREDENTIAL="+w.app.AppCredential)
	return cmd, cancel
}
func (w worklane) process() func(bool) {
	t := w.t
	cmd, cancel := w.command(true)
	var output bytes.Buffer
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return func(success bool) {
		t.Helper()
		err := cmd.Wait()
		cancel()
		if (err == nil) != success {
			t.Fatalf("consumer exit %v, expected success=%v: %s", err, success, output.String())
		}
	}
}

func (w worklane) query(sql string) string {
	w.t.Helper()
	cmd := exec.CommandContext(w.t.Context(), "docker", "exec", os.Getenv("WORKLANE_TEST_POSTGRES"), "psql", "-U", "postgres", "-d", "worklane_test", "-AtX", "-v", "ON_ERROR_STOP=1", "-c", sql)
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatal("Worklane verification query failed", err)
	}
	return strings.TrimSpace(string(out))
}

func (w worklane) snapshot() map[string]any {
	w.t.Helper()
	raw := w.query(fmt.Sprintf(`SELECT coalesce(jsonb_object_agg(kind||'/'||record_id,projection),'{}') FROM open_auth_member_replica WHERE registration_id='%s'`, w.app.ID))
	var rows map[string]any
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		w.t.Fatal(err)
	}
	return rows
}

func (w worklane) assertCurrent() {
	t, s := w.t, w.f.s
	t.Helper()
	var epoch uuid.UUID
	var high, ack int
	if err := s.db.QueryRow("SELECT epoch,high_seq,ack_seq FROM member_feed WHERE registration_id=?", w.app.ID[:]).Scan(&epoch, &high, &ack); err != nil {
		t.Fatal(err)
	}
	progress := w.query(fmt.Sprintf("SELECT epoch||'/'||seq||'/'||phase FROM open_auth_member_progress WHERE registration_id='%s'", w.app.ID))
	if ack != high || progress != fmt.Sprintf("%s/%d/live", epoch, high) {
		t.Fatalf("checkpoint disagreement: local=%s ack=%d high=%d", progress, ack, high)
	}
	want := map[string]any{}
	input := map[string]any{"stream_epoch": epoch, "limit": 10}
	action := "subjects"
	if w.managed {
		action = "history"
	}
	for {
		var data struct {
			Subjects []string         `json:"subjects"`
			History  []map[string]any `json:"memberships"`
			Next     string           `json:"next"`
		}
		appCall(t, s, w.app.AppCredential, "POST", "/members/"+action, input, &data, 200)
		for _, sub := range data.Subjects {
			var fields map[string]any
			appCall(t, s, w.app.AppCredential, "GET", "/subjects/"+sub, nil, &fields, 200)
			for _, k := range []string{"sub", "account_kind", "instant_cutoff", "eligibility"} {
				delete(fields, k)
			}
			want["profile/"+sub] = fields
		}
		for _, rel := range data.History {
			want["membership/"+rel["membership_id"].(string)] = rel
		}
		if data.Next == "" {
			break
		}
		input["after"] = data.Next
	}
	got := w.snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("replica diverged from authorized projection (got %d rows, expected %d)", len(got), len(want))
	}
	t.Logf("%s: matched %d authorized rows, seq=%d", action, len(want), ack)
}

func (w worklane) assertPurged() {
	w.t.Helper()
	if len(w.snapshot()) != 0 || w.query(fmt.Sprintf("SELECT count(*) FROM open_auth_member_progress WHERE registration_id='%s'", w.app.ID)) != "0" {
		w.t.Fatal("revoked data retained")
	}
}

// Intercept a real gateway response once, without substituting application data.
func intercept(s *testServer, path string, after bool, fn func()) {
	original := s.routes.Load()
	var done atomic.Bool
	var h http.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || !done.CompareAndSwap(false, true) {
			(*original).ServeHTTP(rw, r)
			return
		}
		if !after {
			fn()
			(*original).ServeHTTP(rw, r)
			return
		}
		rec := httptest.NewRecorder()
		(*original).ServeHTTP(rec, r)
		fn()
		for k, v := range rec.Header() {
			rw.Header()[k] = v
		}
		rw.WriteHeader(rec.Code)
		_, _ = rw.Write(rec.Body.Bytes())
	})
	s.routes.Store(&h)
}

func requireWorklane(t *testing.T) {
	t.Helper()
	if os.Getenv("WORKLANE_SYNC_BIN") == "" {
		t.Skip("requires Worklane member-sync and isolated PostgreSQL")
	}
	dsn, err := url.Parse(os.Getenv("WORKLANE_TEST_DSN"))
	if err != nil || !net.ParseIP(dsn.Hostname()).IsLoopback() || dsn.Path != "/worklane_test" || os.Getenv("WORKLANE_TEST_POSTGRES") == "" {
		t.Fatal("dedicated loopback worklane_test required")
	}
}

func TestP10WorklaneMemberSync(t *testing.T) {
	requireWorklane(t)
	f := newM3Fixture(t)
	s := f.s
	avatars := profile.NewAvatars(avatarMongo(t, s.db))
	s.avatars = avatars
	s.rebuild(t)
	w := worklane{t: t, f: f}
	const name = "worklane-l1"
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/registrations", "", map[string]any{
		"base_id": f.owner.Base, "app_key": name, "name": name, "client_id": "m3-" + name, "audience": "api-" + name,
		"redirect_uri": s.origin + "/callback/" + name, "ttl_seconds": 172800, "mapping_mode": "partial", "session_policy": "autonomous", "reason": "Worklane member feed verification"}, &w.app, 200)
	business := func() string {
		return w.query(`SELECT md5((SELECT coalesce(jsonb_agg(u ORDER BY id)::text,'') FROM users u)||
 (SELECT coalesce(jsonb_agg(b ORDER BY id)::text,'') FROM open_auth_bindings b))`)
	}
	original := business()
	id := w.app.ID
	grant := map[string]any{"sync_display_name": true, "sync_employee_number": true, "sync_time_zone": true, "sync_avatar": true, "member_sharing": map[string]any{"profile_events": true}}
	f.lifecycle(t, id, "", "configure", "1", grant, 200)
	admit := func(person m3Fixture) {
		requestAdmission(t, s.origin, "/v2/application/admissions", w.app.AppCredential, map[string]string{"session_policy": "autonomous", "access_token": person.applicationToken(t, w.app, name)}, nil, 200)
	}
	admit(f)
	other := consolePerson(t, f, f.owner.Base, "Second")
	f2 := f
	f2.user = other.browser
	admit(f2)
	update := func(b *http.Client, n string) {
		requestJSON(t, b, s.origin, "POST", "/v1/management/me/profile", "", map[string]string{"display_name": "Member " + n, "employee_number": n, "time_zone": "Europe/London", "expected_version": fmt.Sprint(p06Me(t, s, b).Version)}, nil, 200)
	}
	// Hold a stale read during baseline. Two simultaneous workers must not reset the epoch.
	entered, release := make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	defer unblock.Do(func() { close(release) })
	intercept(s, "/v2/application/subjects/"+f.owner.ID.String(), true, func() { close(entered); <-release })
	finish := w.process()
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		unblock.Do(func() { close(release) })
		finish(true)
		t.Fatal("baseline never read subject")
	}
	w.process()(false)
	update(f.user, "100")
	update(f2.user, "200")
	unblock.Do(func() { close(release) })
	finish(true)
	w.assertCurrent()
	// Disconnect in both ambiguity windows, before ACK and after its commit.
	abort := func() { panic(http.ErrAbortHandler) }
	for i, after := range []bool{false, true} {
		update(f.user, fmt.Sprint(110+i))
		intercept(s, "/v2/application/members/ack", after, abort)
		w.process()(false)
		if count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 1-i {
			t.Fatal("unexpected remote ACK position")
		}
		w.process()(true)
		w.assertCurrent()
	}
	// Two concurrent attempts share an optimistic version. Only the winner
	// may advance the member feed.
	var wg sync.WaitGroup
	current := fmt.Sprint(p06Me(t, s, f.user).Version)
	var codes [2]int
	gate := make(chan struct{})
	for i := range codes {
		data, _ := json.Marshal(map[string]string{"display_name": fmt.Sprint("Conflict ", i), "expected_version": current})
		req, err := http.NewRequestWithContext(t.Context(), "POST", s.origin+"/v1/management/me/profile", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", s.origin)
		req.Header.Set("X-CSRF-Token", browserCookie(f.user, s.origin, "open_auth_csrf"))
		req.Header.Set("Idempotency-Key", uuid.NewString())
		req.Header.Set("Content-Type", "application/json")
		wg.Go(func() {
			<-gate
			res, err := f.user.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			codes[i] = res.StatusCode
		})
	}
	close(gate)
	wg.Wait()
	if (codes != [2]int{200, 409} && codes != [2]int{409, 200}) || count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 1 {
		t.Fatalf("unexpected competing writes %v", codes)
	}
	w.process()(true)
	w.assertCurrent()
	// Different writers race for the same registration sequence.
	for i, browser := range []*http.Client{f.user, f2.user} {
		wg.Go(func() {
			for j := range 12 {
				update(browser, fmt.Sprint(300+i*100+j))
			}
		})
	}
	wg.Wait()
	if count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 24 {
		t.Fatal("lost concurrent updates")
	}
	intercept(s, "/v2/application/members/pull", false, abort)
	w.process()(false)
	update(f.user, "500")
	started := time.Now()
	w.process()(true)
	t.Log("reconnect and drain", time.Since(started))
	w.assertCurrent()
	// A failed avatar read must not acknowledge a permanent deletion.
	version := func() string { return fmt.Sprintf("%q", fmt.Sprint(p06Me(t, s, f.user).Version)) }
	assertStatus(t, resourceRequest(t, f.user, s.origin, "PUT", "/v1/profile/avatar", "", version(), uuid.NewString(), "image/png", samplePNG(t, 32)), 200)
	s.avatars = nil
	s.rebuild(t)
	w.process()(false)
	if count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 1 {
		t.Fatal("acknowledged missing blob")
	}
	s.avatars = avatars
	s.rebuild(t)
	w.process()(true)
	w.assertCurrent()
	assertStatus(t, resourceRequest(t, f.user, s.origin, "DELETE", "/v1/profile/avatar", "", version(), uuid.NewString(), "", nil), 200)
	update(f.user, "")
	w.process()(true)
	w.assertCurrent()
	// Kill the pull connection, then leave the same daemon running through retry.
	lost := make(chan struct{})
	intercept(s, "/v2/application/members/pull", false, func() { close(lost); abort() })
	daemon, stop := w.command(false)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lost:
	case <-time.After(6 * time.Second):
		stop()
		_ = daemon.Wait()
		t.Fatal("daemon did not poll")
	}
	update(f.user, "590")
	startRetry := time.Now()
	for count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 0 {
		if time.Since(startRetry) > 12*time.Second {
			stop()
			_ = daemon.Wait()
			t.Fatal("daemon did not resume")
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Log("daemon resumed and acknowledged after", time.Since(startRetry))
	stop()
	_ = daemon.Wait()
	w.assertCurrent()

	// Revoke a field between an authorized read and persistence. The old
	// batch cannot be acknowledged or survive rebuilding in the new epoch.
	update(f.user, "600")
	fetched, proceed := make(chan struct{}), make(chan struct{})
	intercept(s, "/v2/application/subjects/"+f.owner.ID.String(), true, func() {
		close(fetched)
		select {
		case <-proceed:
		case <-time.After(5 * time.Second):
		}
	})
	wait := w.process()
	select {
	case <-fetched:
	case <-time.After(4 * time.Second):
		close(proceed)
		wait(true)
		t.Fatal("no incremental read")
	}
	f.lifecycle(t, id, "", "configure", "2", map[string]any{"sync_employee_number": false}, 200)
	close(proceed)
	wait(true)
	w.assertCurrent()
	f.freeze(t, true, 200)
	w.process()(true)
	w.assertCurrent()
	f.freeze(t, false, 200)
	w.process()(true)
	w.assertCurrent()
	f.lifecycle(t, id, "", "pause", "3", nil, 200)
	w.process()(false)
	w.assertPurged()
	f.lifecycle(t, id, "", "resume", "4", nil, 200)
	w.process()(true)
	w.assertCurrent()
	update(f.user, "601")
	sqlExec(t, s.db, "UPDATE member_feed_event SET created_at=UTC_TIMESTAMP()-INTERVAL 8 DAY WHERE registration_id=?", id[:])
	w.process()(true)
	w.assertCurrent()
	f.lifecycle(t, id, "", "configure", "5", map[string]any{"member_sharing": map[string]any{}}, 200)
	w.process()(false)
	w.assertPurged()
	// Re-enable with the same registration, then rotate its credential.
	f.lifecycle(t, id, "", "configure", "6", grant, 200)
	w.process()(true)
	w.assertCurrent()
	renewed := f.lifecycle(t, id, "", "reissue_application", "7", nil, 200)
	w.process()(false)
	w.assertPurged()
	w.app.AppCredential = renewed.AppCredential
	w.process()(true)
	w.assertCurrent()
	f.lifecycle(t, id, "", "configure", "8", map[string]any{"member_sharing": map[string]any{}}, 200)
	w.process()(false)
	w.assertPurged()
	w.testHistory(other.id)
	if business() != original {
		t.Fatal("worker changed a Worklane user or binding")
	}
}

func (w worklane) testHistory(person uuid.UUID) {
	t, f := w.t, w.f
	w.app = f.register(t, "worklane-history")
	w.managed = true
	policy := map[string]any{"history_org_ids": []uuid.UUID{f.owner.Base}, "history_from": "2020-01-01T00:00:00Z", "history_events": true}
	f.lifecycle(t, w.app.ID, "", "configure", "1", map[string]any{"member_sharing": policy}, 200)
	w.process()(true)
	w.assertCurrent()
	m := map[string]any{"acting_org_id": f.owner.Base, "account_id": person, "valid_from": "2019-01-01T00:00:00Z", "valid_until": "2021-01-01T00:00:00Z", "reason": "Verify shortened history"}
	var result operation.Result
	const path = "/v1/management/memberships/history"
	requestJSON(t, f.user, f.s.origin, "POST", path, "", m, &result, 200)
	w.process()(true)
	w.assertCurrent()
	m["membership_id"], m["expected_version"], m["valid_until"] = result.ID, "1", "2019-06-01T00:00:00Z"
	requestJSON(t, f.user, f.s.origin, "POST", path, "", m, nil, 200)
	w.process()(true)
	w.assertCurrent()
	policy["history_from"] = "2022-01-01T00:00:00Z"
	f.lifecycle(t, w.app.ID, "", "configure", "2", map[string]any{"member_sharing": policy}, 200)
	w.process()(true)
	w.assertCurrent()
	f.lifecycle(t, w.app.ID, "", "configure", "3", map[string]any{"member_sharing": map[string]any{}}, 200)
	w.process()(false)
	w.assertPurged()
}

// A large initial page sequence and a throttled catch-up must leave the
// interactive status check, token exchange and Admit independently usable.
func TestP10WorklaneMemberQuota(t *testing.T) {
	requireWorklane(t)
	f := newM3Fixture(t)
	s := f.s
	w := worklane{t: t, f: f}
	const name = "quota"
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/registrations", "", map[string]any{
		"base_id": f.owner.Base, "app_key": name, "name": name, "client_id": "m3-" + name, "audience": "api-" + name, "redirect_uri": s.origin + "/callback/" + name, "ttl_seconds": 172800, "mapping_mode": "partial", "session_policy": "autonomous", "reason": "quota verification"}, &w.app, 200)
	id := w.app.ID
	f.lifecycle(t, id, "", "configure", "1", map[string]any{"sync_display_name": true, "member_sharing": map[string]any{"profile_events": true}}, 200)
	login := func() {
		appCall(t, s, w.app.AppCredential, "GET", "/status", nil, nil, 200)
		requestAdmission(t, s.origin, "/v2/application/admissions", w.app.AppCredential, map[string]string{"session_policy": "autonomous", "access_token": f.applicationToken(t, w.app, name)}, nil, 200)
	}
	login()
	for i := range 150 {
		person, rel := uuid.New(), uuid.New()
		sqlExec(t, s.db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at) VALUES (?,?,?,'Shared name','active',UTC_TIMESTAMP(6))`, person[:], f.owner.Base[:], fmt.Sprintf("quota-%d", i))
		sqlExec(t, s.db, `INSERT INTO membership(id,account_id,org_id,started_at) VALUES (?,?,?,UTC_TIMESTAMP(6))`, rel[:], person[:], f.owner.Base[:])
		sqlExec(t, s.db, `INSERT INTO app_subject(registration_id,account_id,external_subject,first_bound_at,first_admitted_at) VALUES (?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, id[:], person[:], person.String())
	}
	finish := w.process()
	login()
	finish(true)
	if len(w.snapshot()) != 151 {
		t.Fatal("incomplete baseline")
	}
	for i := range 25 {
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/me/profile", "", map[string]string{"display_name": fmt.Sprint("Change ", i), "time_zone": "Europe/London", "expected_version": fmt.Sprint(p06Me(t, s, f.user).Version)}, nil, 200)
	}
	// Simulate exhausting the current window. A sync status check consumes
	// the last slot and pull is throttled. No data may be lost or ACKed.
	sqlExec(t, s.db, `UPDATE rate_limit_bucket SET attempts=239,window_start=UTC_TIMESTAMP()+INTERVAL 15 SECOND,expires_at=UTC_TIMESTAMP()+INTERVAL 25 SECOND WHERE purpose='member-http'`)
	finish = w.process()
	login()
	finish(false)
	if count(t, s.db, "SELECT attempts FROM rate_limit_bucket WHERE purpose='member-http'") != 241 || count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 25 || len(w.snapshot()) != 151 {
		t.Fatal("member quota or checkpoint mismatch")
	}
	if os.Getenv("WORKLANE_TEST_BACKOFF") == "1" {
		// Exercise the real 60-second daemon backoff without slowing routine runs.
		cmd, stop := w.command(false)
		var log bytes.Buffer
		cmd.Stderr = &log
		started := time.Now()
		if err := cmd.Start(); err != nil {
			stop()
			t.Fatal(err)
		}
		t.Cleanup(func() {
			stop()
			if cmd.ProcessState == nil {
				_ = cmd.Wait()
			}
		})
		login()
		for count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 0 {
			if time.Since(started) > 80*time.Second {
				t.Fatal("daemon never recovered")
			}
			time.Sleep(250 * time.Millisecond)
		}
		stop()
		_ = cmd.Wait()
		if time.Since(started) < 60*time.Second || !strings.Contains(log.String(), "OpenAuth rate limit") {
			t.Fatal("missing throttle backoff")
		}
		t.Log("daemon resumed after", time.Since(started))
	} else {
		sqlExec(t, s.db, "DELETE FROM rate_limit_bucket WHERE purpose='member-http'")
		finish = w.process()
		login()
		finish(true)
	}
	if count(t, s.db, "SELECT COUNT(*) FROM member_feed_event WHERE registration_id=?", id[:]) != 0 || len(w.snapshot()) != 151 {
		t.Fatal("catch-up failed")
	}
}
