package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFrontendReadsCurrentBuild(t *testing.T) {
	dir := t.TempDir()
	write := func(asset string) {
		t.Helper()
		doc := `<!doctype html><head></head><body><script type="module" src="/assets/` + asset + `"></script></body>`
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("before.js")
	f, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	f.Register(mux)
	noncePattern := regexp.MustCompile(`name="csp-nonce" content="([^"]+)"`)
	last := ""
	for _, asset := range []string{"before.js", "after.js"} {
		write(asset)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/account", nil))
		content := w.Body.String()
		match := noncePattern.FindStringSubmatch(content)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(content, asset) || len(match) != 2 || match[1] == last ||
			!strings.Contains(w.Header().Get("Content-Security-Policy"), "'nonce-"+match[1]+"'") {
			t.Fatal("page did not use the current build and unique CSP nonce")
		}
		last = match[1]
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "noto-serif-sc-ui-abcd1234.woff2"), []byte("font"), 0600); err != nil {
		t.Fatal(err)
	}
	font := httptest.NewRecorder()
	mux.ServeHTTP(font, httptest.NewRequest("GET", "/assets/noto-serif-sc-ui-abcd1234.woff2", nil))
	if font.Code != 200 || font.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatal("expected an immutable font asset")
	}
	for path, want := range map[string]int{
		"/manual": http.StatusOK, "/manual/identity": http.StatusNotFound, "/manual/organization": http.StatusNotFound,
		"/manual/applications": http.StatusNotFound, "/manual/integration": http.StatusNotFound,
		"/manual/integration/guide": http.StatusNotFound, "/manual/integration/protocol": http.StatusNotFound,
		"/onboarding": http.StatusNotFound, "/onboarding/guide": http.StatusNotFound,
		"/onboarding/protocol": http.StatusNotFound, "/onboarding/missing": http.StatusNotFound, "/manual/missing": http.StatusNotFound,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("GET %s status = %d, want %d", path, w.Code, want)
		}
	}
}

func TestContinueAuthorization(t *testing.T) {
	w := httptest.NewRecorder()
	ContinueAuthorization(w, `https://app.example.test/callback?code=a&state=b"><script>`)
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Location") != "" || w.Header().Get("Referrer-Policy") != "no-referrer" ||
		w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") ||
		!strings.Contains(body, `http-equiv="refresh"`) || !strings.Contains(body, "code=a&amp;state=b") || strings.Contains(body, "<script>") {
		t.Fatal("unexpected authorization continuation response")
	}
}
