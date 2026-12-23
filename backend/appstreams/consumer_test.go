package appstreams

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHistoryPages(t *testing.T) {
	for _, mode := range []string{"complete", "changed", "old_protocol", "cycle", "single_page_missing_version", "single_page_missing_fields", "single_page_complete", "malformed_current", "malformed_later_history"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in map[string]string
				if json.NewDecoder(r.Body).Decode(&in) != nil {
					t.Error("bad request")
				}
				version, protocol, next := `,"version":"v1"`, "v3", "cursor"
				fields := `,"fields":{"employment_start":{"state":"verified","value":"2026-01-01"}}`
				start, end := "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"
				if mode == "old_protocol" {
					protocol = "v2"
				}
				if in["after"] != "" {
					start, end = end, "2026-01-03T00:00:00Z"
					if mode == "changed" {
						version = `,"version":"v2"`
					}
					if mode != "cycle" {
						next = ""
					}
				}
				history := `[{"from":"` + start + `","until":"` + end + `"` + fields + `}]`
				if mode == "malformed_later_history" && in["after"] != "" {
					history = strings.Replace(history, `"2026-01-01"`, `{}`, 1)
				}
				if mode == "malformed_current" {
					fields = strings.Replace(fields, `"2026-01-01"`, `{}`, 1)
				}
				if strings.HasPrefix(mode, "single_page") {
					next, history = "", "[]"
				}
				if mode == "single_page_missing_version" {
					version = ""
				}
				if mode == "single_page_missing_fields" {
					fields = ""
				}
				io.WriteString(w, `{"registration_id":"reg","authorization_version":"version","epoch":"epoch","gap":false,"committed_seq":"0","delivered_seq":"0","acked_seq":"0","recovery_generation":"0","directory_version":"0","protocol":"`+protocol+`","stream":"personnel","ready":true,"policy":{"subscribe":["employment_start"]},"next":"`+next+`","personnel":{"person_id":"p","as_of":"2026-01-04T00:00:00Z","history":`+history+fields+version+`}}`)
			}))
			defer srv.Close()
			c := Consumer{Issuer: srv.URL, Registration: "reg", Stream: "personnel", Client: srv.Client()}
			s := status{Auth: "version", Epoch: "epoch"}
			s.Policy.Subscribe = []string{"employment_start"}
			data, e := c.read(context.Background(), s, "p")
			if mode == "complete" || mode == "single_page_complete" {
				if e != nil || mode == "complete" && !strings.Contains(string(data), `"until":"2026-01-03T00:00:00Z"`) {
					t.Fatal(string(data), e)
				}
			} else if len(data) > 0 || (!errors.Is(e, ErrRebuild) && !errors.Is(e, ErrUnavailable)) {
				t.Fatal("partial install", string(data), e)
			}
		})
	}
}
func TestChangedRanges(t *testing.T) {
	old := []byte(`{"history":[{"from":"2026-01-01T00:00:00Z","until":"2026-02-01T00:00:00Z","fields":{"old":"private"}}]}`)
	next := []byte(`{"history":[{"from":"2026-01-15T00:00:00Z","until":"2026-02-15T00:00:00Z"},{"from":"2026-04-01T00:00:00Z","until":"2026-05-01T00:00:00Z"}]}`)
	v, e := reviewRanges(old, next, nil)
	if e != nil || string(v) != `[{"from":"2026-01-01T00:00:00Z","until":"2026-02-15T00:00:00Z"},{"from":"2026-04-01T00:00:00Z","until":"2026-05-01T00:00:00Z"}]` {
		t.Fatal(string(v), e)
	}
	if v, e = reviewRanges(old, nil, nil); e != nil || strings.Contains(string(v), "private") || !strings.Contains(string(v), "2026-02-01") {
		t.Fatal(string(v), e)
	}
}

func TestRequiredStreamStatus(t *testing.T) {
	fields := map[string]any{
		"registration_id": "reg", "stream": "personnel", "protocol": "v3",
		"policy": map[string]any{"subscribe": []string{"staff_number"}},
		"epoch":  "epoch", "authorization_version": "version", "ready": true, "gap": false,
		"committed_seq": "0", "delivered_seq": "0", "acked_seq": "0",
		"recovery_generation": "0", "directory_version": "0",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(fields)
	}))
	defer srv.Close()
	c := Consumer{Issuer: srv.URL, Registration: "reg", Stream: "personnel", Client: srv.Client()}
	for _, action := range []string{"status", "start", "pull", "read", "page", "ack"} {
		predecessor := status{Epoch: "epoch", Auth: "version"}
		if _, err := c.call(t.Context(), action, predecessor, nil); err != nil {
			t.Fatalf("%s: valid zero values rejected: %v", action, err)
		}
		// Keep the complete envelope between cases, including originally zero fields.
		names := []string{"registration_id", "stream", "protocol", "policy", "epoch", "authorization_version", "ready", "gap", "committed_seq", "delivered_seq", "acked_seq", "recovery_generation", "directory_version"}
		for _, name := range names {
			value := fields[name]
			delete(fields, name)
			if _, err := c.call(t.Context(), action, predecessor, nil); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("%s: missing %s: %v", action, name, err)
			}
			fields[name] = nil
			if _, err := c.call(t.Context(), action, predecessor, nil); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("%s: null %s: %v", action, name, err)
			}
			fields[name] = value
		}
	}
}
