package acceptance_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
)

func TestP11FileDenialAudit(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	mongo := avatarMongo(t, s.db)
	s.avatars = profile.NewAvatars(mongo)
	s.rebuild(t)
	h := setupHR(t, f)
	meta := platform.FileInput{
		HRContext: platform.HRContext{Base: f.owner.Base, Grant: h.editID},
		Person:    f.owner.ID, Request: uuid.New(), Category: "contract", Object: uuid.New(), Name: "private-name.png",
	}
	metadata, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	body := samplePNG(t, 32)
	const uploadKey = "file-denial-original"
	upload := func(key string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "POST", s.origin+"/v1/personnel/files/upload", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", s.origin)
		req.Header.Set("X-CSRF-Token", browserCookie(h.editor.browser, s.origin, "open_auth_csrf"))
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-File-Metadata", base64.RawURLEncoding.EncodeToString(metadata))
		res, err := h.editor.browser.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	var file operation.Result
	readJSONResponse(t, upload(uploadKey), &file, 200)
	requestJSON(t, f.user, s.origin, "POST", "/v1/personnel/grants", "", platform.GrantWrite{
		HRGrant: platform.HRGrant{ID: h.editID, Base: meta.Base, Account: h.editor.id, Role: "editor", Version: 1},
		Action:  "pause", Reason: "private pause reason",
	}, nil, 200)

	assertDenied := func(res *http.Response, action string, fileID uuid.UUID) {
		t.Helper()
		requestID, err := uuid.Parse(res.Header.Get("X-Request-ID"))
		assertStatus(t, res, 403)
		if err != nil {
			t.Fatal(err)
		}
		if count(t, s.db, "SELECT COUNT(*) FROM audit_entry WHERE request_id=?", requestID[:]) != 1 {
			t.Fatal("expected one audit entry for", requestID)
		}
		var page platform.Page[platform.AuditEntry]
		requestJSON(t, h.reviewer.browser, s.origin, "POST", "/v1/personnel/query", "", platform.HRQuery{
			View: "audit", HRContext: platform.HRContext{Base: meta.Base, Grant: h.reviewID}, Person: meta.Person, Search: action,
		}, &page, 200)
		for _, entry := range page.Data {
			if entry.Request == nil || *entry.Request != requestID {
				continue
			}
			if entry.Actor == nil || *entry.Actor != h.editor.id || entry.Subject == nil || *entry.Subject != meta.Person ||
				entry.Org == nil || *entry.Org != meta.Base || entry.ActingOrg != nil || entry.Operation != nil ||
				entry.Action != action || entry.Outcome != "denied" || entry.Result != "ACCESS_DENIED" {
				t.Fatal("incorrect denied file audit", entry)
			}
			want := map[string]string{
				"requested_personnel_request_id": `"` + meta.Request.String() + `"`, "requested_grant_id": `"` + h.editID.String() + `"`,
				"grant_id": `"` + h.editID.String() + `"`, "grant_state": `"paused"`, "grant_version": "2",
				"category": `"contract"`, "expected_version": "0", "required_fields": `["files","contract"]`,
			}
			if fileID != uuid.Nil {
				want["requested_file_id"] = `"` + fileID.String() + `"`
			}
			if len(entry.Details) != len(want) {
				t.Fatal("unexpected audit detail fields", entry.Details)
			}
			for field, value := range want {
				var compact bytes.Buffer
				if err := json.Compact(&compact, entry.Details[field]); err != nil || compact.String() != value {
					t.Fatalf("unexpected audit detail %s: %s", field, entry.Details[field])
				}
			}
			return
		}
		t.Fatal("missing denied file audit for", requestID)
	}
	assertDenied(upload("file-denial-new-upload"), "personnel_file_upload", uuid.Nil)
	assertDenied(upload(uploadKey), "personnel_file_upload", uuid.Nil)
	remove := platform.RemoveFile{FileInput: meta, ID: file.ID}
	data, err := json.Marshal(remove)
	if err != nil {
		t.Fatal(err)
	}
	res := resourceRequest(t, h.editor.browser, s.origin, "POST", "/v1/personnel/files/remove", "", "", "file-denial-remove", "application/json", data)
	assertDenied(res, "personnel_file_remove", file.ID)
	if count(t, s.db, "SELECT COUNT(*) FROM personnel_file WHERE id=? AND NOT bound", file.ID[:]) != 1 ||
		count(t, s.db, "SELECT COUNT(*) FROM personnel_file") != 1 {
		t.Fatal("denied write changed staged material metadata")
	}
	if n, err := mongo.Collection("personnel_blob").CountDocuments(t.Context(), bson.M{}); err != nil || n != 1 {
		t.Fatal("denied write changed staged material bodies", n, err)
	}

	remove.Base = uuid.New()
	sqlExec(t, s.db, "INSERT INTO organization(id,kind,name,state) VALUES(?,'base','Unrelated file audit base','active')", remove.Base[:])
	data, err = json.Marshal(remove)
	if err != nil {
		t.Fatal(err)
	}
	res = resourceRequest(t, h.editor.browser, s.origin, "POST", "/v1/personnel/files/remove", "", "", "file-denial-other-base", "application/json", data)
	requestID, err := uuid.Parse(res.Header.Get("X-Request-ID"))
	assertStatus(t, res, 403)
	if err != nil {
		t.Fatal(err)
	}
	if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE request_id=? AND action='personnel_file_remove'
 AND actor_id=? AND outcome='denied' AND scope_org_id IS NULL AND acting_org_id IS NULL AND subject_id IS NULL AND safe_details IS NULL`,
		requestID[:], h.editor.id[:]) != 1 {
		t.Fatal("unverified base or person attributed to a denied file write")
	}
}
