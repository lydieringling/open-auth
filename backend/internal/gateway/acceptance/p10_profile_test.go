package acceptance_test

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"open-auth/internal/authenticator/profile"
)

func TestP10Profile(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	read := func(b *http.Client) profile.View {
		var v profile.View
		requestJSON(t, b, s.origin, "GET", "/v1/profile", "", nil, &v, 200)
		return v
	}
	const path = "/v1/management/me/profile"
	input := func(b *http.Client, n string) map[string]string {
		v := read(b)
		return map[string]string{"display_name": v.Display, "employee_number": n, "expected_version": strconv.FormatUint(v.Version, 10)}
	}
	patch := func(b *http.Client, n string, status int) {
		requestJSON(t, b, s.origin, "POST", path, "", input(b, n), nil, status)
	}
	member := consolePerson(t, f, f.owner.Base, "Login history")
	if read(member.browser).PreviousLogin != nil {
		t.Fatal("first login has history")
	}
	var first time.Time
	if err := s.db.QueryRow("SELECT last_login_at FROM account WHERE id=?", member.id[:]).Scan(&first); err != nil {
		t.Fatal(err)
	}
	failed := newBrowser(t)
	res, err := failed.Get(s.origin + "/platform/login")
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 303)
	res, err = failed.Get(s.origin + res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 200)
	res, err = failed.PostForm(s.origin+"/oidc/login", url.Values{"username": {member.Login}, "password": {"invalid-password"}, "interaction": {browserCookie(failed, s.origin, "open_auth_interaction")}})
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 401)
	second := newBrowser(t)
	loginBrowser(t, second, s.origin, member.Login, member.Password, nil)
	previous := read(second).PreviousLogin
	if previous == nil || !previous.Equal(first) || read(member.browser).PreviousLogin != nil {
		t.Fatal("session history not isolated")
	}
	third := newBrowser(t)
	loginBrowser(t, third, s.origin, member.Login, member.Password, nil)
	if !read(third).PreviousLogin.After(*previous) || !read(second).PreviousLogin.Equal(*previous) {
		t.Fatal("unstable login history")
	}
	patch(f.user, "0001", 400)
}

func TestP10ProfileMigration(t *testing.T) {
	db := databaseAtBaseline(t, profileMigration)
	for range 2 {
		applyMigration(t, db, profileMigration)
	}
	if count(t, db, "SELECT baseline_version FROM schema_baseline") != 15 {
		t.Fatal("baseline not upgraded")
	}
}
