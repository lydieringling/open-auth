package acceptance_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/platform"
)

func TestP11SharingWriteDenialAudit(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	h := setupHR(t, f)
	base, registration := f.owner.Base, f.register(t, "sharing-write-audit").ID
	draft := platform.HRSharingDraft{
		Base: base, Registration: registration, Version: 999,
		Policy: memberfeed.Policy{
			Read: []string{"employment_start", "private-field"}, Subscribe: []string{"employment_start"},
			Orgs: []uuid.UUID{base}, Purpose: "private-purpose",
			Expires: new(time.Now().UTC().Add(time.Hour).Truncate(time.Second)),
		},
	}
	current := count(t, s.db, "SELECT version FROM app_registration WHERE id=?", registration[:])
	confirm := platform.ConfirmHR{
		HRContext: platform.HRContext{Base: base, Grant: h.editID}, Registration: registration, Version: draft.Version, Policy: draft.Policy,
	}
	post := func(browser *http.Client, path string, in any, status int) uuid.UUID {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		res := resourceRequest(t, browser, s.origin, "POST", "/v1/personnel/"+path, "", "", uuid.NewString(), "application/json", body)
		id, err := uuid.Parse(res.Header.Get("X-Request-ID"))
		assertStatus(t, res, status)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const scoped = `SELECT COUNT(*) FROM audit_entry WHERE request_id=? AND scope_org_id=? AND registration_id=? AND action=?
 AND outcome='denied' AND result_code=? AND acting_org_id IS NULL AND subject_id IS NULL
 AND safe_details->>'$.expected_version'='999' AND safe_details->>'$.registration_version'=?
 AND safe_details->>'$.requested_read[0]'='employment_start' AND safe_details->>'$.requested_subscribe[0]'='employment_start'
 AND safe_details NOT LIKE '%private-%'`
	draftID := post(h.lead.browser, "sharing-draft", draft, 403)
	if count(t, s.db, scoped+" AND actor_id=?", draftID[:], base[:], registration[:], "personnel_prepare_sharing", "ACCESS_DENIED", current, h.lead.id[:]) != 1 {
		t.Fatal("missing scoped audit for unauthorized sharing draft")
	}
	confirmationID := post(h.editor.browser, "confirm", confirm, 403)
	if count(t, s.db, scoped+" AND actor_id=? AND safe_details->>'$.grant_id'=? AND safe_details->>'$.grant_version'='1'",
		confirmationID[:], base[:], registration[:], "personnel_confirm", "ACCESS_DENIED", current, h.editor.id[:], h.editID.String()) != 1 {
		t.Fatal("missing grant context for unauthorized confirmation")
	}
	conflictID := post(f.admin, "sharing-draft", draft, 409)
	if count(t, s.db, scoped, conflictID[:], base[:], registration[:], "personnel_prepare_sharing", "VERSION_CONFLICT", current) != 1 {
		t.Fatal("missing verified current version for a stale sharing draft")
	}
	confirm.Grant = h.leadID
	conflictID = post(h.lead.browser, "confirm", confirm, 409)
	if count(t, s.db, scoped, conflictID[:], base[:], registration[:], "personnel_confirm", "VERSION_CONFLICT", current) != 1 {
		t.Fatal("missing verified current version for a stale confirmation")
	}
	draft.Base = uuid.New()
	sqlExec(t, s.db, "INSERT INTO organization(id,kind,name,state) VALUES(?,'base','Unrelated sharing base','active')", draft.Base[:])
	wrongBaseID := post(h.lead.browser, "sharing-draft", draft, 403)
	if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE request_id=? AND action='personnel_prepare_sharing'
 AND outcome='denied' AND registration_id IS NULL AND scope_org_id IS NULL AND safe_details IS NULL`, wrongBaseID[:]) != 1 {
		t.Fatal("an unrelated registration was attributed to the supplied base")
	}
	if count(t, s.db, "SELECT COUNT(*) FROM personnel_confirmation") != 0 || count(t, s.db, "SELECT COUNT(*) FROM personnel_sharing_draft") != 0 {
		t.Fatal("rejected sharing operation persisted a draft or confirmation")
	}
}
