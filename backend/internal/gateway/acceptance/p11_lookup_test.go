package acceptance_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/directorypilot"
)

func TestP11Lookup(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	post := func(b *http.Client, path string, in, out any, status int) {
		t.Helper()
		requestJSON(t, b, f.s.origin, "POST", "/v1/personnel/"+path, "", in, out, status)
	}
	q := func(b *http.Client, g uuid.UUID, view, search string, out any, status int) {
		t.Helper()
		post(b, "query", map[string]any{"base_id": base, "grant_id": g, "view": view, "search": search}, out, status)
	}
	pilot := p06Pilot(t, f, "p11-lookup", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{base}, false, nil)
	var choices platform.Page[platform.HRChoice]
	q(h.lead.browser, h.leadID, "registrations", "", &choices, 200)
	if len(choices.Data) != 1 || choices.Data[0].ID != pilot.app.ID || choices.Data[0].Version != 2 {
		t.Fatal(choices)
	}
	q(h.lead.browser, h.leadID, "sharing_orgs", base.String(), &choices, 200)
	if len(choices.Data) != 1 || choices.Data[0].ID != base {
		t.Fatal(choices)
	}
	q(h.editor.browser, h.editID, "registrations", "", nil, 403)
	policy := map[string]any{"read": []string{"employment_start"}, "org_ids": []uuid.UUID{base}, "expires_at": time.Now().UTC().Add(time.Hour).Truncate(time.Second), "purpose": "fixture"}
	in := map[string]any{"base_id": base, "registration_id": pilot.app.ID, "expected_version": "2", "policy": policy}
	var token map[string]string
	post(h.lead.browser, "sharing-draft", in, nil, 403)
	post(f.admin, "sharing-draft", in, &token, 200)
	detail := map[string]any{"base_id": base, "grant_id": h.leadID, "view": "sharing_detail", "draft": token["draft"]}
	var d struct {
		platform.HRSharingDraft
		Name string `json:"name"`
	}
	post(h.lead.browser, "query", detail, &d, 200)
	if d.Name == "" || d.Policy.Purpose != "fixture" || d.Registration != pilot.app.ID {
		t.Fatal(d)
	}
	detail["draft"] = "invalid"
	post(h.lead.browser, "query", detail, nil, 400)
	detail["draft"] = token["draft"]
	in["grant_id"] = h.leadID
	var confirmation operation.Result
	post(h.lead.browser, "confirm", in, &confirmation, 200)
	policy["confirmation_id"] = confirmation.ID
	f.lifecycle(t, pilot.app.ID, "", "configure", "2", map[string]any{"streams": map[string]any{"personnel": policy}}, 200)
	post(h.lead.browser, "query", detail, nil, 409)

	person := consolePerson(t, f, base, "Zebra")
	p := proposal(person.id, personnel.Fact{ID: person.id, Kind: "employment", From: "2020-01-01"})
	p.Grant = h.editID
	p.Base = base
	var preview platform.Preview
	post(h.editor.browser, "preview", p, &preview, 200)
	p.Preview = preview.Token
	post(h.editor.browser, "submit", p, nil, 200)
	var requests platform.Page[platform.HRRequest]
	q(h.reviewer.browser, h.reviewID, "tasks", "Z**", &requests, 200)
	if len(requests.Data) != 1 || requests.Data[0].PersonLabel != "Z**" || requests.Data[0].ApplicantLabel != "H**" {
		t.Fatal(requests)
	}
	q(h.editor.browser, h.editID, "requests", "Zebra", &requests, 200)
	if len(requests.Data) != 0 {
		t.Fatal("hidden name searchable")
	}
	q(h.lead.browser, h.leadID, "audit", "", nil, 403)
	var entries platform.Page[platform.AuditEntry]
	// A subordinate organization cannot be inferred from a base audit entry.
	dept := p06Organization(t, f, base, f.owner.ID, "department", "Audit department")
	var scoped operation.Result
	post(h.lead.browser, "grants", map[string]any{"base_id": base, "authority_id": h.leadID, "account_id": h.reviewer.id, "role": "reviewer", "action": "issue", "scope": map[string]any{"org_id": dept, "fields": []string{"audit"}}, "reason": "local audit"}, &scoped, 200)
	q(h.reviewer.browser, scoped.ID, "audit", "", nil, 403)
	q(h.lead.browser, h.leadID, "sharing_orgs", "Audit department", &choices, 200)
	if len(choices.Data) != 1 || choices.Data[0].ID != dept {
		t.Fatal(choices)
	}

	q(h.reviewer.browser, h.reviewID, "audit", "personnel_submit", &entries, 200)
	if len(entries.Data) != 1 || entries.Data[0].Request == nil {
		t.Fatal(entries)
	}
	q(h.reviewer.browser, h.reviewID, "grant_history", "", nil, 403)
	post(h.lead.browser, "grants", map[string]any{"base_id": base, "authority_id": h.leadID, "id": h.editID, "version": "1", "role": "editor", "account_id": h.editor.id, "action": "revoke", "reason": "lookup test"}, nil, 200)
	var history platform.Page[platform.HRGrantRecord]
	q(h.lead.browser, h.leadID, "grant_history", "", &history, 200)
	if len(history.Data) != 1 || history.Data[0].State != "revoked" || history.Data[0].ID != h.editID {
		t.Fatal(history)
	}
	transitions := history.Data[0].Transitions
	if len(transitions) != 1 || transitions[0].Reason != "lookup test" ||
		count(t, f.s.db, `SELECT COUNT(*) FROM audit_entry WHERE operation_id=? AND safe_details->>'$.reason' IS NOT NULL`, transitions[0].Operation[:]) != 0 {
		t.Fatal("revocation reason must be recorded under the authorized transition")
	}
	q(h.editor.browser, h.editID, "audit", "", nil, 403)
	sqlExec(t, f.s.db, "UPDATE personnel_grant SET valid_until=UTC_TIMESTAMP(6) WHERE id=?", scoped.ID[:])
	q(h.lead.browser, h.leadID, "grant_history", "", &history, 200)
	if len(history.Data) != 2 {
		t.Fatal(history)
	}
	for _, record := range history.Data {
		if record.ID == scoped.ID && record.State != "expired" {
			t.Fatal(record)
		}
	}
	q(h.reviewer.browser, h.reviewID, "audit", "", &entries, 200)
	if len(entries.Data) == 0 {
		t.Fatal("missing personnel audit")
	}
	for _, entry := range entries.Data {
		if !strings.HasPrefix(entry.Action, "personnel_") {
			t.Fatal(entry)
		}
	}

	// Each read is itself audited. New entries must not displace older rows on page two.
	for i := 0; i < 51; i++ {
		q(h.lead.browser, h.leadID, "registrations", "", &choices, 200)
	}
	q(h.reviewer.browser, h.reviewID, "audit", "personnel_registrations", &entries, 200)
	if len(entries.Data) != 50 || entries.Next == "" {
		t.Fatal("missing audit cursor")
	}
	next := map[string]any{"base_id": base, "grant_id": h.reviewID, "view": "audit", "search": "personnel_registrations", "cursor": entries.Next}
	var tail platform.Page[platform.AuditEntry]
	post(h.reviewer.browser, "query", next, &tail, 200)
	if len(tail.Data) < 2 || tail.Data[0].At.After(entries.Data[49].At) || tail.Data[0].ID == entries.Data[49].ID {
		t.Fatal("audit pagination")
	}
	next["search"] = "personnel_submit"
	post(h.reviewer.browser, "query", next, nil, 400)
}

func TestP11SharingOrganizationModes(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	root := p06Organization(t, f, base, f.owner.ID, "department", "Branch")
	otherBase := uuid.New()
	sqlExec(t, f.s.db, `INSERT INTO organization(id,kind,name,state) VALUES(?,'base','Second base','active')`, otherBase[:])
	var exact []uuid.UUID
	for range 65 {
		id := uuid.New()
		sqlExec(t, f.s.db, `INSERT INTO organization(id,parent_id,kind,name,state) VALUES(?,?,'group','Synthetic group','active')`, id[:], root[:])
		exact = append(exact, id)
	}
	pilot := p06Pilot(t, f, "p11-tree", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{root}, false, nil)
	if err := pilot.node.SyncDirectory(t.Context()); err != nil {
		t.Fatal(err)
	}
	post := func(b *http.Client, path string, in, out any, status int) {
		t.Helper()
		requestJSON(t, b, f.s.origin, "POST", "/v1/personnel/"+path, "", in, out, status)
	}
	var tree application.SharingTree
	post(h.lead.browser, "query", map[string]any{"base_id": base, "registration_id": pilot.app.ID, "grant_id": h.leadID, "view": "sharing_tree"}, &tree, 200)
	if len(tree.Nodes) != 67 || !slices.Equal(tree.Directory, []uuid.UUID{root}) || tree.Revision == "" {
		t.Fatal("incomplete organization tree")
	}
	var global application.SharingTree
	post(f.admin, "query", map[string]any{"registration_id": pilot.app.ID, "view": "sharing_tree"}, &global, 200)
	if !slices.ContainsFunc(global.Nodes, func(node application.SharingOrganization) bool { return node.ID == otherBase }) {
		t.Fatal("the directory manager lost the explicit cross-base root choice")
	}
	post(h.lead.browser, "query", map[string]any{"base_id": otherBase, "grant_id": h.leadID, "view": "sharing_tree"}, nil, 403)
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	policy := memberfeed.Policy{Read: []string{"employment_start"}, Subscribe: []string{"employment_start"}, Orgs: exact, Expires: &expiry, Purpose: "fixture"}
	makeDraft := func(version uint64, policy memberfeed.Policy) string {
		t.Helper()
		var out map[string]string
		post(f.admin, "sharing-draft", platform.HRSharingDraft{Base: base, Registration: pilot.app.ID, Version: version, Policy: policy}, &out, 200)
		return out["draft"]
	}
	checkDraft := func(draft string, status int) application.SharingCoverage {
		t.Helper()
		var out application.SharingCoverage
		post(h.lead.browser, "query", map[string]any{"base_id": base, "grant_id": h.leadID, "draft": draft, "view": "sharing_detail"}, &out, status)
		return out
	}
	approve := func(version uint64, policy memberfeed.Policy, scope string) uuid.UUID {
		t.Helper()
		var out operation.Result
		post(h.lead.browser, "confirm", platform.ConfirmHR{HRContext: platform.HRContext{Base: base, Grant: h.leadID},
			Registration: pilot.app.ID, Version: version, Policy: policy, ScopeVersion: scope}, &out, 200)
		return out.ID
	}
	configure := func(version string, policy memberfeed.Policy, status int) {
		t.Helper()
		f.lifecycle(t, pilot.app.ID, "", "configure", version, map[string]any{"streams": map[string]any{"personnel": policy}}, status)
	}
	coverage := checkDraft(makeDraft(2, policy), 200)
	if len(coverage.Current) != 65 || slices.Contains(coverage.Current, root) {
		t.Fatal("exact selection expanded beyond the chosen organizations")
	}
	policy.Confirmation = approve(2, policy, coverage.Version)
	configure("2", policy, 200)
	exactGeneration := startStream(t, f, pilot.app.AppCredential, memberfeed.HRStream)
	dynamic := policy
	dynamic.Confirmation, dynamic.Orgs, dynamic.OrgRoots = uuid.Nil, nil, []uuid.UUID{root, exact[0]}
	foreign := dynamic
	foreign.OrgRoots = []uuid.UUID{otherBase}
	post(f.admin, "sharing-draft", platform.HRSharingDraft{Base: base, Registration: pilot.app.ID, Version: 3, Policy: foreign}, nil, 403)
	draft := makeDraft(3, dynamic)
	coverage = checkDraft(draft, 200)
	if len(coverage.Current) != 66 {
		t.Fatal("branch did not cover more than 64 descendants")
	}
	stale := dynamic
	stale.Confirmation = approve(3, dynamic, coverage.Version)
	child := p06Organization(t, f, root, f.owner.ID, "group", "New descendant")
	checkDraft(draft, 409)
	configure("3", stale, 409)
	var status application.StreamResult
	appCall(t, f.s, pilot.app.AppCredential, "GET", "/streams/personnel/status", nil, &status, 200)
	if status.Authorization != exactGeneration.Authorization || status.Epoch != exactGeneration.Epoch {
		t.Fatal("an exact grant changed when a child was added")
	}
	coverage = checkDraft(makeDraft(3, dynamic), 200)
	if !slices.Contains(coverage.Current, child) {
		t.Fatal("new descendant missing from refreshed confirmation")
	}
	dynamic.Confirmation = approve(3, dynamic, coverage.Version)
	configure("3", dynamic, 200)
	p06Member(t, f, child, h.lead.id)
	var person application.StreamResult
	appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/read", map[string]any{"person_id": h.lead.id}, &person, 200)
	if person.Personnel == nil || person.Personnel.Person != h.lead.id {
		t.Fatal("the new branch did not cover the current membership")
	}
	generation := startStream(t, f, pilot.app.AppCredential, memberfeed.HRStream)
	newChild := p06Organization(t, f, root, f.owner.ID, "group", "After approval")
	appCall(t, f.s, pilot.app.AppCredential, "GET", "/streams/personnel/status", nil, &status, 200)
	if status.Authorization == generation.Authorization || status.Epoch != uuid.Nil || !slices.Equal(status.Policy.OrgRoots, []uuid.UUID{root}) {
		t.Fatal("branch expansion retained the old authorization or epoch")
	}
	appCall(t, f.s, pilot.app.AppCredential, "POST", "/streams/personnel/ack", map[string]any{
		"authorization_version": generation.Authorization, "epoch": generation.Epoch, "ack_seq": "0",
	}, nil, 409)
	if count(t, f.s.db, `SELECT COUNT(*) FROM audit_entry WHERE scope_org_id=? AND registration_id=? AND action='personnel_sharing_scope'
 AND safe_details->>'$.organization_id'=? AND safe_details->>'$.current'='added'`, base[:], pilot.app.ID[:], newChild.String()) != 1 {
		t.Fatal("missing organization expansion audit")
	}
	// Exercise the page boundary with an existing dynamic grant and a
	// narrower exact policy. A stale page must never complete a new tree.
	query := map[string]any{"base_id": base, "registration_id": pilot.app.ID, "grant_id": h.leadID, "view": "sharing_tree"}
	post(h.lead.browser, "query", query, &tree, 200)
	addGroups := func(n int) {
		var args []any
		for range n {
			id := uuid.New()
			args = append(args, id[:], root[:])
		}
		sqlExec(t, f.s.db, "INSERT INTO organization(id,parent_id,kind,name,state) VALUES "+strings.TrimSuffix(strings.Repeat("(?,?,'group','Limit','active'),", n), ","), args...)
	}
	type treePage struct {
		application.SharingTree
		Next string `json:"next_cursor"`
	}
	addGroups(5000 - len(tree.Nodes))
	var first, last treePage
	post(h.lead.browser, "query", query, &first, 200)
	if len(first.Nodes) != 5000 || first.Next != "" {
		t.Fatal("incorrect 5000 node boundary")
	}
	addGroups(1)
	post(h.lead.browser, "query", query, &first, 200)
	if len(first.Nodes) != 5000 || first.Next == "" {
		t.Fatal("missing continuation")
	}
	query["cursor"] = first.Next
	post(h.lead.browser, "query", query, &last, 200)
	if len(last.Nodes) != 1 || last.Next != "" || first.Revision != last.Revision || last.Nodes[0].ID == first.Nodes[4999].ID {
		t.Fatal("incorrect final page")
	}
	addGroups(1)
	post(h.lead.browser, "query", query, nil, 409)
	policy.Orgs, policy.Confirmation = exact[:1], uuid.Nil
	if scope := checkDraft(makeDraft(4, policy), 200); !slices.Equal(scope.Current, policy.Orgs) {
		t.Fatal("large tree changed exact coverage")
	}
	configure("4", policy, 200)
	configure("5", memberfeed.Policy{}, 200)
	p08DrainMessages(t, func() (bool, error) { return f.s.platform.MaterializeMemberActivity(t.Context()) })
	var messages platform.Page[platform.Message]
	requestJSON(t, h.lead.browser, f.s.origin, "GET", personalMessages, "", nil, &messages, 200)
	for _, message := range messages.Data {
		for _, change := range message.Changes {
			if change.Action == "personnel_sharing" && change.Result == "scope_changed" && change.Registration == pilot.app.ID {
				return
			}
		}
	}
	t.Fatal("base lead did not receive the effective scope change")
}
