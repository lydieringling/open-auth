package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleRouteInventory(t *testing.T) {
	const id = "bbbbbbbb-1111-4444-8000-0123456789ab"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head></head><body></body></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	pages.Register(mux)
	for _, route := range consolePages {
		parts := strings.Split(route.pattern, "/")
		for i, part := range parts {
			if part == "{side}" {
				parts[i] = "source"
			} else if strings.HasPrefix(part, "{") {
				parts[i] = id
			}
		}
		path := strings.Join(parts, "/")
		t.Run(path, func(t *testing.T) {
			if !ValidReturnPath(path) {
				t.Fatal("page missing from login return allowlist")
			}
			for _, method := range []string{"GET", "HEAD"} {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest(method, path, nil))
				if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
					w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "'nonce-") {
					t.Fatalf("unexpected %s page response %d", method, w.Code)
				}
			}
		})
	}
	for _, path := range []string{
		"/account/requests?action=create", "/account/messages/" + id,
		"/account/audit?record=" + id,
		"/account?view=profile", "/account?view=personnel", "/orgs/personnel", "/account/messages?kind=personnel", "/account?view=security", "/account?section=messages&unread=true",
		"/orgs/personnel?role=" + id + "&version=1&tab=tasks",
		"/orgs/personnel?role=" + id + "&version=1&tab=audit",
		"/orgs/personnel/people/" + id + "?role=" + id + "&version=2&as_of=2026-12-23T04%3A30%3A00.000Z",
		"/orgs/personnel/people/" + id + "/history?role=" + id + "&revision=18446744073709551615",
		"/orgs/personnel/people/" + id + "/position?role=" + id,
		"/orgs/personnel/requests/" + id + "/withdraw?role=" + id + "&version=2",
		"/orgs/personnel/tasks/" + id + "/review?role=" + id,
		"/orgs/personnel/grants/issue?role=" + id,
		"/orgs/personnel/grants/current?role=" + id,
		"/orgs/personnel/grants/" + id + "/revoke?role=" + id + "&version=3",
		"/orgs/personnel/confirmation?role=" + id + "&version=1",
		"/account/messages?kind=member_change&unread=true",
		"/account?section=messages", "/account?section=messages&message=" + id, "/account?section=audit&record=" + id,
		"/system/organizations?node=" + id, "/system/registrations?action=create",
		"/system/registrations/" + id + "?view=directory", "/system/accounts/" + id + "?action=alias",
		"/system/accounts/" + id + "?action=hireDate", "/organizations?account=" + id + "&action=hireDate",
		"/system/organizations/" + id + "/members/" + id + "?action=hireDate",
		"/orgs/" + id + "/members/" + id + "?action=hireDate",
		"/orgs/" + id + "/members?action=add", "/orgs/" + id + "/grants/" + id + "?action=grant",
		"/account/requests/" + id + "?decision=withdraw",
		"/orgs/" + id + "/approvals/" + id + "/target?decision=approve",
		"/system/audit?operation=" + id + "&task=" + id,
		"/system/audit?tab=personal&record=" + id,
		"/orgs/" + id + "/audit?tab=personal&record=" + id, "/audit?tab=personal&record=" + id,
		"/applications?app=" + id + "&view=sources&source=" + id + "&action=revoke",
		"/approvals?request=" + id + "&side=",
	} {
		if !ValidReturnPath(path) {
			t.Errorf("rejected valid console target %q", path)
		}
	}
	for _, path := range []string{
		"/account/messages/" + id + "?token=redacted", "/system/organizations?node=foreign",
		"/orgs/" + id + "/members?action=duty", "/account/applications?launch_url=https://other.invalid",
		"/account/", "/system/accounts/missing", "/orgs/" + id + "/missing",
		"/account/requests/" + id + "?code=redacted", "/account?return=%2Fsystem",
		"/account?section=management", "/account?section=messages&message=missing",
		"/account?view=other", "/account?view=profile&section=audit", "/account?view=profile&view=profile", "/orgs/personnel?person=foreign",
		"/orgs/personnel?role=foreign", "/orgs/personnel?version=1", "/orgs/personnel?role=00000000-0000-0000-0000-000000000000",
		"/orgs/personnel?role=" + id + "&version=0", "/orgs/personnel?role=" + id + "&tab=other",
		"/orgs/personnel/people/not-an-id", "/orgs/personnel/people/" + id + "/history?revision=18446744073709551616",
		"/orgs/personnel/people/" + id + "?as_of=2026-02-30T00%3A00%3A00.000Z",
		"/orgs/personnel/people/" + id + "/change?as_of=2026-12-23T00%3A00%3A00.000Z",
		"/orgs/personnel/requests/" + id + "/review", "/orgs/personnel/tasks/" + id + "/withdraw",
		"/account?unread=true", "/account/messages?kind=other",
		"/account?section=messages&message=" + id + "&message=" + id,
		"/account/audit?record=bad", "/account/audit?tab=management",
		"/organizations?org=" + id + "&org=" + id, "/system/audit?task=%2f", "/system/audit#fragment",
		"/orgs/" + id + "/approvals/" + id + "/other", "/system/registrations/" + id + "?view=other",
		"/system%2faudit", "/assets/app.js", "/v1/management/me", "/credentials/password",
		"//example.invalid/account", "https://example.invalid/account", "/account\\other",
	} {
		if ValidReturnPath(path) {
			t.Errorf("accepted invalid console target %q", path)
		}
	}
	if !CrossBaseReturnPath("/account/audit?record="+id) || !CrossBaseReturnPath("/account?section=messages&message="+id) ||
		!CrossBaseReturnPath("/account?view=profile") || CrossBaseReturnPath("/account?view=security") || CrossBaseReturnPath("/account?view=personnel") ||
		CrossBaseReturnPath("/system/audit?tab=personal") || CrossBaseReturnPath("/orgs/personnel") ||
		CrossBaseReturnPath("/orgs/personnel/people/"+id+"/position?role="+id) {
		t.Fatal("unexpected return target for a restricted session")
	}
	for _, path := range []string{"/orgs/" + id + "/missing", "/orgs/not-an-id", "/orgs/personnel/people/not-an-id",
		"/orgs/personnel/tasks/" + id + "/withdraw", "/v1/management/example", "/assets/missing.js"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s received %d, want 404", path, w.Code)
		}
	}
}
