package acceptance_test

import (
	"bytes"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
)

func TestP09PersonalApplicationBranding(t *testing.T) {
	f := newM3Fixture(t)
	other := createTestBase(t, f.s, f.admin, f.adminPassword, "P09 second base")
	member := consolePerson(t, f, f.owner.Base, "P09 member")
	otherMember := consolePerson(t, other, other.owner.Base, "P09 second base member")
	withLogo, withoutLogo := f.register(t, "p09-branding"), f.register(t, "p09-no-logo")
	logo := samplePNG(t, 24)
	assertStatus(t, resourceRequest(t, http.DefaultClient, f.s.origin, "PUT", "/v2/application/branding/logo",
		withLogo.AppCredential, `"0"`, uuid.NewString(), "image/png", logo), 200)

	var guest operation.Result
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/management/accounts", "", map[string]string{
		"kind": "cross_base", "display_name": "P09 cross-base member", "reason": "isolated personal application test",
	}, &guest, 200)
	cross := newBrowser(t)
	password := setManagedPassword(t, f, cross, guest.ID, "activate")
	loginBrowser(t, cross, f.s.origin, guest.Login, password, nil)

	applicationFor := func(browser *http.Client, id uuid.UUID) (application.PersonalApplication, bool) {
		t.Helper()
		var apps []application.PersonalApplication
		requestJSON(t, browser, f.s.origin, "GET", "/v1/management/me/applications", "", nil, &apps, 200)
		index := slices.IndexFunc(apps, func(app application.PersonalApplication) bool { return app.ID == id })
		if index < 0 {
			return application.PersonalApplication{}, false
		}
		return apps[index], true
	}
	readLogo := func(browser *http.Client, id uuid.UUID) *http.Response {
		t.Helper()
		return resourceRequest(t, browser, f.s.origin, "GET", "/v1/management/me/applications/"+id.String()+"/logo?v=1", "", "", "", "", nil)
	}
	checkLogo := func(browser *http.Client) {
		t.Helper()
		res := readLogo(browser, withLogo.ID)
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, res, 200)
		if res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, logo) {
			t.Fatal("incorrect personal Logo response")
		}
	}
	for _, browser := range []*http.Client{member.browser, cross} {
		app, visible := applicationFor(browser, withLogo.ID)
		if !visible || !app.HasLogo || app.BrandingVersion != 1 || !app.Available || app.UnavailableReason != "" {
			t.Fatalf("incorrect branding projection: %+v", app)
		}
		checkLogo(browser)
	}
	plain, visible := applicationFor(member.browser, withoutLogo.ID)
	if !visible || plain.HasLogo {
		t.Fatal("default Logo fixture must be visible without branding")
	}
	assertStatus(t, readLogo(member.browser, withoutLogo.ID), 404)
	assertStatus(t, readLogo(otherMember.browser, withLogo.ID), 404)
	assertStatus(t, readLogo(newBrowser(t), withLogo.ID), 401)

	f.lifecycle(t, withLogo.ID, "", "pause", "1", nil, 200)
	paused, visible := applicationFor(member.browser, withLogo.ID)
	if !visible || paused.Available || paused.QuickLogin || paused.UnavailableReason != "registration_paused" {
		t.Fatalf("incorrect paused projection: %+v", paused)
	}
	checkLogo(member.browser)
	if _, visible := applicationFor(cross, withLogo.ID); visible {
		t.Fatal("paused application remained visible to cross-base account")
	}
	assertStatus(t, readLogo(cross, withLogo.ID), 404)
}
