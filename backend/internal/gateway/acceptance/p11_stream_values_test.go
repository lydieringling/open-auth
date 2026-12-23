package acceptance_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/appstreams"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/directorypilot"
)

func TestP11StreamFieldValidation(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	ctx := t.Context()
	base, person := f.owner.Base, f.owner.ID
	pilot := p06Pilot(t, f, "p11-read-field", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{base}, false, nil)
	if err := pilot.node.SyncDirectory(ctx); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range strings.Split(appstreams.Schema, ";") {
		if strings.TrimSpace(stmt) != "" {
			sqlExec(t, pilot.db, stmt)
		}
	}
	fields := []string{"employment_start"}
	policy := map[string]any{"read": fields, "subscribe": fields, "org_ids": []uuid.UUID{base}, "expires_at": time.Now().UTC().Add(time.Hour).Truncate(time.Second), "purpose": "field validation fixture"}
	var confirm operation.Result
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/confirm", "", map[string]any{"base_id": base, "grant_id": h.leadID, "registration_id": pilot.app.ID, "expected_version": "2", "policy": policy}, &confirm, 200)
	policy["confirmation_id"] = confirm.ID
	f.lifecycle(t, pilot.app.ID, "", "configure", "2", map[string]any{"streams": map[string]any{"personnel": policy}}, 200)
	consumer := appstreams.Consumer{DB: pilot.db, Issuer: f.s.origin, Registration: pilot.app.ID.String(), Stream: "personnel", Credential: pilot.app.AppCredential, Client: http.DefaultClient}
	status := func() application.StreamResult {
		t.Helper()
		var out application.StreamResult
		appCall(t, f.s, pilot.app.AppCredential, "GET", "/streams/personnel/status", nil, &out, 200)
		return out
	}
	sync := func() {
		t.Helper()
		if err := consumer.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	readDate := func(date string) {
		t.Helper()
		raw, err := consumer.Read(ctx, person.String())
		if err != nil || !strings.Contains(string(raw), date) {
			t.Fatalf("replica read got %v, want %s: %v", string(raw), date, err)
		}
	}

	sync()
	h.employment(t, f, person, "2020-01-01")
	broken := consumer
	broken.Client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		res, err := http.DefaultTransport.RoundTrip(req)
		if err != nil || res.StatusCode != http.StatusOK || !strings.HasSuffix(req.URL.Path, "/read") {
			return res, err
		}
		var envelope struct {
			Personnel struct {
				Fields map[string]map[string]json.RawMessage `json:"fields"`
			} `json:"personnel"`
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &envelope); err != nil || string(envelope.Personnel.Fields["employment_start"]["value"]) != `"2020-01-01"` {
			return nil, errors.New("fixture: missing expected verified date")
		}
		body := strings.Replace(string(raw), `"2020-01-01"`, `{}`, 1)
		res.Body = io.NopCloser(strings.NewReader(body))
		res.ContentLength = int64(len(body))
		return res, nil
	})}
	if err := broken.Sync(ctx); !errors.Is(err, appstreams.ErrUnavailable) {
		t.Fatalf("malformed date: %v", err)
	}
	before := status()
	if before.Ack != 0 || before.High != 1 || count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_member_stream WHERE installed AND seq=0") != 1 {
		t.Fatalf("malformed date advanced replica: ACK %d, high %d", before.Ack, before.High)
	}
	if raw, err := consumer.Read(ctx, person.String()); len(raw) != 0 || !errors.Is(err, appstreams.ErrUnavailable) {
		t.Fatalf("read after failed batch got %s: %v", raw, err)
	}
	sync()
	if recovered := status(); recovered.Epoch != before.Epoch || recovered.Ack != recovered.High || recovered.Ack != 1 {
		t.Fatalf("corrected response did not retry the same event: %+v", recovered)
	}
	readDate("2020-01-01")

	corruptStoredDate := func() {
		t.Helper()
		sqlExec(t, pilot.db, `UPDATE open_auth_member_stream_value SET payload=JSON_SET(payload,'$.fields.employment_start.value',JSON_OBJECT()) WHERE object_key=?`, person.String())
	}
	// Simulate a malformed value already acknowledged by an older consumer.
	corruptStoredDate()
	if raw, err := consumer.Read(ctx, person.String()); len(raw) != 0 || !errors.Is(err, appstreams.ErrRebuild) {
		t.Fatalf("acknowledged malformed replica got %s: %v", raw, err)
	}
	sync()
	readDate("2020-01-01")

	// Simulate a batch persisted by the older consumer whose ACK never arrived.
	h.employment(t, f, person, "2019-01-01")
	broken.Client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/ack") {
			return nil, errors.New("fixture: ACK not delivered")
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	if err := broken.Sync(ctx); err == nil || count(t, pilot.db, "SELECT COUNT(*) FROM open_auth_member_stream WHERE installed AND seq=1") != 1 {
		t.Fatalf("pending ACK fixture did not persist: %v", err)
	}
	corruptStoredDate()
	if err := consumer.Sync(ctx); !errors.Is(err, appstreams.ErrRebuild) {
		t.Fatalf("pending malformed replica accepted: %v", err)
	}
	if pending := status(); pending.Ack != 0 || pending.High != 1 {
		t.Fatalf("pending malformed date advanced ACK: %+v", pending)
	}
	sync()
	readDate("2019-01-01")
}
