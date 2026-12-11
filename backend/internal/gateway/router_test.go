package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"open-auth/internal/authenticator/platform"
	"open-auth/internal/config"
	"open-auth/internal/gateway/webui"
)

func TestBrowserNotFoundPage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head></head><body></body></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := webui.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var settings config.Settings
	settings.OIDC.Issuer = "https://auth.example/identity"
	settings.OIDC.PlatformRedirect = "https://auth.example/login/callback"
	handler := Handler(settings, nil, nil, &platform.Service{}, pages, time.Second, func(context.Context) bool { return true })

	const pageMarker = `<meta name="page-status" content="404">`
	for _, tc := range []struct {
		method, path string
		status       int
		page404      bool
	}{
		{http.MethodGet, "/unknown-page", http.StatusNotFound, true},
		{http.MethodHead, "/manual/missing", http.StatusNotFound, true},
		{http.MethodGet, "/orgs/not-an-id", http.StatusNotFound, true},
		{http.MethodGet, "/system/accounts/bbbbbbbb-1111-4444-8000-0123456789ab", http.StatusOK, false},
		{http.MethodGet, "/assets/missing.js", http.StatusNotFound, false},
		{http.MethodGet, "/v1/missing", http.StatusNotFound, false},
		{http.MethodGet, "/v2/public/missing", http.StatusNotFound, false},
		{http.MethodGet, "/platform/missing", http.StatusNotFound, false},
		{http.MethodGet, "/identity/oidc/missing", http.StatusNotFound, false},
		{http.MethodGet, "/identity/.well-known/missing", http.StatusNotFound, false},
		{http.MethodGet, "/health/missing", http.StatusNotFound, false},
		{http.MethodGet, "/identity/oidc/token", http.StatusMethodNotAllowed, false},
		{http.MethodPost, "/unknown-page", http.StatusNotFound, false},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.method != http.MethodHead && strings.Contains(w.Body.String(), pageMarker) != tc.page404 {
				t.Fatalf("body = %q; want page marker = %t", w.Body, tc.page404)
			}
			if tc.page404 && (w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" ||
				!strings.Contains(w.Header().Get("Content-Security-Policy"), "'nonce-") || w.Header().Get("Location") != "") {
				t.Fatalf("unexpected 404 page headers: %v", w.Header())
			}
		})
	}
}
