package application

import "testing"

func TestApplicationRoot(t *testing.T) {
	for raw, want := range map[string]string{
		"https://app.example.org:9443/oauth/callback?tenant=test": "https://app.example.org:9443/",
		"http://127.0.0.1:9001/launch?pilot=1":                    "http://127.0.0.1:9001/",
		"https://[::1]/login":                                     "https://[::1]/",
		"https://user:password@example.org/":                      "",
		"javascript:alert(1)":                                     "",
		"/relative":                                               "",
	} {
		if got := applicationRoot(raw); got != want {
			t.Errorf("applicationRoot(%q) = %q, want %q", raw, got, want)
		}
	}
}
