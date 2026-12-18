package acceptance_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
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
	app := f.register(t, "employee")
	admitted := f.admit(t, app, "employee")
	check := func(number, kind string) {
		var out application.KnownSubject
		appCall(t, s, app.AppCredential, "GET", "/subjects/"+admitted.Subject, nil, &out, 200)
		if out.EmployeeNumber != number || out.Kind != kind {
			t.Fatalf("bad subject projection %+v", out)
		}
	}
	patch(f.user, " A 5 ", 400)
	patch(f.user, "  001Ab-9  ", 200)
	var audit map[string]any
	requestJSON(t, f.user, s.origin, "GET", personalAudit+"?category=identity", "", nil, &audit, 200)
	data, _ := json.Marshal(audit)
	if !bytes.Contains(data, []byte("profile_employee_number")) || bytes.Contains(data, []byte("001Ab-9")) {
		t.Fatal("missing or unredacted employee number change")
	}
	check("", "standard")
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"sync_employee_number": true}, 200)
	check("001Ab-9", "standard")
	legacy := input(f.user, "")
	delete(legacy, "employee_number")
	requestJSON(t, f.user, s.origin, "POST", path, "", legacy, nil, 200)
	check("001Ab-9", "standard")
	legacy["account_id"] = member.id.String()
	requestJSON(t, f.user, s.origin, "POST", path, "", legacy, nil, 400)
	f.freeze(t, true, 200)
	check("", "")
	patch(member.browser, "001aB-9", 409)
	f.freeze(t, false, 200)
	patch(f.user, "002", 200)
	patch(member.browser, "001ab-9", 200)
	check("002", "standard")
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"sync_employee_number": false}, 200)
	check("", "standard")
	patch(f.user, "  ", 200)
	if read(f.user).EmployeeNumber != nil {
		t.Fatal("empty number not released")
	}
	base := uuid.New()
	sqlExec(t, s.db, "INSERT INTO organization(id,kind,name,state) VALUES (?,'base','P10 other base','active')", base[:])
	other := consolePerson(t, f, base, "Other base member")
	responses := make(chan *http.Response, 2)
	for b, n := range map[*http.Client]string{member.browser: "000xy", other.browser: " 000XY "} {
		body, _ := json.Marshal(input(b, n))
		go func() {
			responses <- resourceRequest(t, b, s.origin, "POST", path, "", "", uuid.NewString(), "application/json", body)
		}()
	}
	winners := 0
	for range 2 {
		r := <-responses
		if r.StatusCode == 409 {
			assertBusinessError(t, r, 409, "EMPLOYEE_NUMBER_TAKEN")
		} else {
			winners++
			assertStatus(t, r, 200)
		}
	}
	if winners != 1 || count(t, s.db, "SELECT COUNT(*) FROM account WHERE employee_number='000xy'") != 1 {
		t.Fatal("global uniqueness failed")
	}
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
