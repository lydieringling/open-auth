package acceptance_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/platform"
)

func TestP11ScheduledVacancyAndDenials(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	s := f.s
	reviewer := platform.GrantWrite{Action: "pause", Reason: "private pause marker", HRGrant: platform.HRGrant{
		ID: h.reviewID, Base: base, Account: h.reviewer.id, Role: "reviewer", Version: 1,
	}}
	requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/grants", "", reviewer, nil, 403)
	if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE scope_org_id=? AND subject_id=? AND actor_id=?
 AND outcome='denied' AND action='personnel_grant_pause' AND request_id IS NOT NULL
 AND safe_details->>'$.grant_id'=? AND safe_details->>'$.grant_authority_id'=? AND safe_details->>'$.grant_version'='1'
 AND safe_details NOT LIKE '%private pause marker%'`, base[:], h.reviewer.id[:], h.editor.id[:], h.reviewID.String(), h.leadID.String()) != 1 {
		t.Fatal("missing, unscoped or unsafe grant denial")
	}
	// A separate reviewer grant still cannot authorize the applicant's own decision.
	var own operation.Result
	requestJSON(t, h.lead.browser, s.origin, "POST", "/v1/personnel/grants", "", platform.GrantWrite{
		Action: "issue", Reason: "review other requests", HRGrant: platform.HRGrant{
			Base: base, Account: h.editor.id, Role: "reviewer", Authority: h.leadID, Scope: platform.HRScope{Fields: []string{"employment"}},
		},
	}, &own, 200)
	var requests []uuid.UUID
	for i, name := range []string{"First", "Second"} {
		var p operation.Result
		requestJSON(t, f.user, s.origin, "POST", "/v1/management/accounts", "", map[string]any{
			"acting_org_id": base, "display_name": name, "reason": "scheduled conflict",
		}, &p, 200)
		in := proposal(p.ID, personnel.Fact{ID: p.ID, Kind: "employment", From: "2020-01-01"})
		in.Base, in.Grant = base, h.editID
		in.Effective = time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		var preview platform.Preview
		requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/preview", "", in, &preview, 200)
		in.Preview = preview.Token
		requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
		d := platform.HRDecision{ID: in.ID, Grant: []uuid.UUID{h.reviewID, own.ID}[i], Version: 1, Decision: "approve", Reason: "private decision marker"}
		requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/decide", "", d, nil, 403)
		if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE scope_org_id=? AND subject_id=? AND actor_id=?
 AND outcome='denied' AND action='personnel_decide' AND request_id IS NOT NULL
 AND safe_details->>'$.personnel_request_id'=? AND safe_details->>'$.requested_grant_id'=? AND safe_details->>'$.applicant_grant_id'=?
 AND safe_details NOT LIKE '%private decision marker%'`, base[:], p.ID[:], h.editor.id[:], in.ID.String(), d.Grant.String(), h.editID.String()) != 1 {
			t.Fatal("missing, unscoped or unsafe decision denial")
		}
		d.Grant = h.reviewID
		requestJSON(t, h.reviewer.browser, s.origin, "POST", "/v1/personnel/decide", "", d, nil, 200)
		requests = append(requests, in.ID)
	}
	reviewer.Action, reviewer.Authority = "revoke", h.leadID
	requestJSON(t, h.lead.browser, s.origin, "POST", "/v1/personnel/grants", "", reviewer, nil, 200)
	for i, recipient := range []uuid.UUID{h.lead.id, f.owner.ID} {
		if i == 1 {
			lead := platform.GrantWrite{Action: "revoke", Reason: "vacate lead", HRGrant: platform.HRGrant{
				ID: h.leadID, Base: base, Account: h.lead.id, Role: "lead", Version: 1,
			}}
			requestJSON(t, f.user, s.origin, "POST", "/v1/personnel/grants", "", lead, nil, 200)
		}
		id := requests[i]
		sqlExec(t, s.db, "UPDATE personnel_request SET effective_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE id=?", id[:])
		if ok, err := s.platform.ProcessPersonnel(t.Context()); err != nil || !ok {
			t.Fatal(ok, err)
		}
		p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
		const sent = `SELECT COUNT(*) FROM platform_message m JOIN member_activity a ON m.member_activity_id=a.id
 WHERE a.changes->>'$[0].reference_id'=? AND a.changes->>'$[0].result'='conflict'`
		if count(t, s.db, sent, id.String()) != 2 ||
			count(t, s.db, sent+" AND a.recipient_id=? AND a.changes->>'$[0].action'='personnel_result_vacancy'", id.String(), recipient[:]) != 1 ||
			count(t, s.db, sent+" AND a.recipient_id=?", id.String(), h.editor.id[:]) != 1 {
			t.Fatal("expected only the applicant and the current vacancy recipient", i)
		}
	}
}

func TestP11ContractWarningScope(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	p := consolePerson(t, f, f.owner.Base, "Signing snapshot")
	h.employment(t, f, p.id, "2020-01-01")
	// A previously valid end date becomes impossible when another reviewer
	// approves a contract while this request is still pending.
	pending := proposal(p.id, personnel.Fact{ID: p.id, Kind: "employment", From: "2020-01-01", Until: "2021-01-01"})
	pending.Base, pending.Grant, pending.Version = f.owner.Base, h.editID, 1
	var original platform.Preview
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", pending, &original, 200)
	pending.Preview = original.Token
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", pending, nil, 200)
	c := personnel.Fact{ID: uuid.New(), Kind: "contract", Employment: p.id, From: "2020-01-01", Contract: &personnel.Contract{
		Number: "Signed", Type: "primary", Hire: "2099-01-01", Position: "Manager",
		Period: personnel.Period{Kind: "indefinite", From: "2020-01-01"}, Trial: personnel.Period{Kind: "none"},
	}}
	in := proposal(p.id, c)
	in.Base, in.Grant, in.Version = f.owner.Base, h.editID, 1
	var v platform.Preview
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", in, &v, 200)
	if len(v.Warnings) != 1 || v.Warnings[0].Code != "signing_date_differs" || v.Warnings[0].Object != c.ID {
		t.Fatal("missing snapshot discrepancy", v.Warnings)
	}
	in.Preview = v.Token
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
	q := platform.HRQuery{View: "tasks", Request: in.ID, HRContext: platform.HRContext{Base: in.Base, Grant: h.reviewID}}
	var tasks platform.Page[platform.HRRequest]
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", q, &tasks, 200)
	if len(tasks.Data) != 1 || tasks.Data[0].Impact == nil || len(tasks.Data[0].Impact.Warnings) != 1 || tasks.Data[0].Impact.Warnings[0] != v.Warnings[0] {
		t.Fatal("snapshot discrepancy missing at review")
	}
	d := platform.HRDecision{ID: in.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "original signed date verified"}
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, 200)
	var limited operation.Result
	grant := platform.GrantWrite{Action: "issue", Reason: "employment only", HRGrant: platform.HRGrant{
		Base: in.Base, Role: "editor", Account: h.editor.id, Authority: h.leadID, Scope: platform.HRScope{Fields: []string{"employment"}},
	}}
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/grants", "", grant, &limited, 200)
	end := proposal(p.id, personnel.Fact{ID: p.id, Kind: "employment", From: "2020-01-01", Until: "2021-01-01"})
	end.Base, end.Version = in.Base, 2
	for _, id := range []uuid.UUID{h.editID, limited.ID} {
		end.Grant = id
		raw, err := json.Marshal(end)
		if err != nil {
			t.Fatal(err)
		}
		response := resourceRequest(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", "", "", "application/json", raw)
		var conflict platform.Preview
		err = json.NewDecoder(response.Body).Decode(&conflict)
		response.Body.Close()
		if err != nil || response.StatusCode != 409 || len(conflict.Warnings) != 1 || conflict.Token != "" {
			t.Fatal(response.StatusCode, err, conflict.Warnings)
		}
		want := platform.PreviewWarning{Code: "outside_employment", Kind: "contract", Object: c.ID}
		if id == limited.ID {
			want = platform.PreviewWarning{Code: "refer_to_personnel"}
		}
		if conflict.Warnings[0] != want {
			t.Fatal("unexpected scope of dependent warning", conflict.Warnings)
		}
	}

	grant.Role, grant.Account = "reviewer", h.reviewer.id
	var limitedReview operation.Result
	requestJSON(t, h.lead.browser, f.s.origin, "POST", "/v1/personnel/grants", "", grant, &limitedReview, 200)
	q.Request = pending.ID
	for _, id := range []uuid.UUID{h.reviewID, limitedReview.ID} {
		q.Grant = id
		var result platform.Page[platform.HRRequest]
		requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", q, &result, 200)
		if len(result.Data) != 1 || result.Data[0].Impact == nil {
			t.Fatal("missing conflicting employment task")
		}
		impact := result.Data[0].Impact
		want := platform.PreviewWarning{Code: "outside_employment", Kind: "contract", Object: c.ID}
		if id == limitedReview.ID {
			want = platform.PreviewWarning{Code: "refer_to_personnel"}
		}
		if impact.Conflict != "changed" || impact.Token != "" || len(impact.Before) != 1 || impact.Before[0].Kind != "employment" || len(impact.After) != 1 || impact.After[0].Until != "2021-01-01" || len(impact.Warnings) != 1 || impact.Warnings[0] != want {
			t.Fatalf("unexpected scoped conflict: %+v", impact)
		}
	}
	d.ID, d.Grant = pending.ID, limitedReview.ID
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, 409)
	d.Decision, d.Reason = "reject", "Return for correction"
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, 200)
}
