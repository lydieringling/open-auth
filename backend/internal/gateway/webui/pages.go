package webui

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"html"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
)

type Pages struct{ dir fs.FS }

func Open(dir string) (*Pages, error) {
	root := os.DirFS(dir)
	info, err := fs.Stat(root, "index.html")
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fs.ErrInvalid
	}
	return &Pages{dir: root}, nil
}

func (f *Pages) Register(mux *http.ServeMux) {
	assets := http.FileServerFS(f.dir)
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		// Vite fingerprints font URLs. Reuse them across login and dashboard loads.
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		assets.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, path := range []string{
		"/{$}", "/manual",
		"/register",
		"/credentials/action", "/credentials/recovery", "/credentials/password", "/credentials/email", "/credentials/email-confirm",
	} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { f.render(w, nil, http.StatusOK) })
	}
	for _, route := range consolePages {
		mux.HandleFunc("GET "+route.pattern, func(w http.ResponseWriter, r *http.Request) {
			if !matchPage(route.pattern, strings.Split(r.URL.Path, "/")) {
				f.notFound(w)
				return
			}
			f.render(w, nil, http.StatusOK)
		})
	}
}

// WithNotFoundPage handles unregistered browser page entries after the mux checks its routes.
func (f *Pages) WithNotFoundPage(mux *http.ServeMux, servicePrefixes ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			for _, prefix := range servicePrefixes {
				if r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/") {
					mux.ServeHTTP(w, r)
					return
				}
			}
			if _, pattern := mux.Handler(r); pattern == "" {
				f.notFound(w)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (f *Pages) notFound(w http.ResponseWriter) {
	f.render(w, map[string]string{"page-status": "404"}, http.StatusNotFound)
}

func (f *Pages) Login(w http.ResponseWriter, action, interaction, logo string, failed bool, status int) {
	data := map[string]string{"login-action": action, "login-interaction": interaction, "login-logo": logo, "login-failed": strconv.FormatBool(failed)}
	f.render(w, data, status)
}

func (f *Pages) render(w http.ResponseWriter, data map[string]string, status int) {
	w.Header().Set("Cache-Control", "no-store")
	index, err := fs.ReadFile(f.dir, "index.html")
	if err != nil {
		http.Error(w, "页面暂时无法加载", http.StatusServiceUnavailable)
		return
	}
	var bits [18]byte
	rand.Read(bits[:])
	nonce := base64.RawStdEncoding.EncodeToString(bits[:])
	var meta strings.Builder
	meta.WriteString("<meta name=\"csp-nonce\" content=\"")
	meta.WriteString(nonce)
	meta.WriteString("\">")
	for key, value := range data {
		meta.WriteString("<meta name=\"")
		meta.WriteString(key)
		meta.WriteString("\" content=\"")
		meta.WriteString(html.EscapeString(value))
		meta.WriteString("\">")
	}
	page := bytes.Replace(index, []byte("</head>"), []byte(meta.String()+"</head>"), 1)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'nonce-"+nonce+"'; font-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	w.Write(page)
}

func (f *Pages) Logout(w http.ResponseWriter, action, confirmation string) {
	f.render(w, map[string]string{"logout-action": action, "logout-confirmation": confirmation}, http.StatusOK)
}

// ContinueAuthorization accepts only the engine's validated redirect URI.
// The document has no external resources, scripts, or form targets.
func ContinueAuthorization(w http.ResponseWriter, callback string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	target := html.EscapeString(callback)
	w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=` + target + `"><title>OpenAuth</title><a href="` + target + `">继续前往应用 / Continue</a></html>`))
}
