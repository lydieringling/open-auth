package acceptance_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"open-auth/appdirectory"
	"open-auth/internal/directorypilot"
)

func TestP08HireDateProjection(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	dept := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P08 Directory scope")
	member := consolePerson(t, f, dept, "P08 Directory employee")
	p06Member(t, f, dept, f.owner.ID)
	detail := p08Member(t, f, f.admin, uuid.Nil, member.id)
	manager := p08Member(t, f, f.admin, uuid.Nil, f.owner.ID)
	setMember := p08HireDate(t, f, f.admin, uuid.Nil, member.id, "2012-07-08", detail.Version, "", 200)
	p08HireDate(t, f, f.admin, uuid.Nil, f.owner.ID, nil, manager.Version, "", 200)
	allowed := p06Pilot(t, f, "p08-directory-allowed", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{dept}, false, nil)
	peer := p06Pilot(t, f, "p08-directory-peer", directorypilot.Administrative, "mirror", "maintenance", []uuid.UUID{dept}, false, nil)
	lookup := f.register(t, "p08-directory-lookup")
	configure := func(id uuid.UUID, version, mode, permission string, hire bool) {
		t.Helper()
		requestJSON(t, f.admin, s.origin, "POST", "/v1/management/registrations/"+id.String()+"/directory", "", map[string]any{
			"mapping_mode": mode, "permission": permission, "local_accounts": "maintenance", "root_ids": []uuid.UUID{dept},
			"include_hire_date": hire, "expected_version": version, "reason": "Isolated P08 field projection",
		}, nil, 200)
	}
	configure(allowed.app.ID, "2", "complete", "mirror", true)
	configure(lookup.ID, "1", "partial", "lookup", true)
	var identity, exempt appdirectory.Identity
	for id, who := range map[uuid.UUID]*appdirectory.Identity{member.id: &identity, f.owner.ID: &exempt} {
		if err := s.db.QueryRow("SELECT issuer,subject FROM engine_subject WHERE account_id=?", id[:]).Scan(&who.Issuer, &who.Subject); err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range []struct {
		who   appdirectory.Identity
		value string
	}{{identity, `"2012-07-08"`}, {exempt, `null`}} {
		var out map[string]json.RawMessage
		appCall(t, s, lookup.AppCredential, "POST", "/directory/lookup", fixture.who, &out, 200)
		if string(out["hire_date"]) != fixture.value {
			t.Fatalf("precise lookup returned %s, expected %s", out["hire_date"], fixture.value)
		}
		var oldConsumer struct {
			PersonID uuid.UUID `json:"person_id"`
			State    string    `json:"state"`
		}
		wire, err := json.Marshal(out)
		if err != nil || json.Unmarshal(wire, &oldConsumer) != nil || oldConsumer.PersonID == uuid.Nil || oldConsumer.State != "active" {
			t.Fatal("the P07 projection shape could not consume a P08 response")
		}
	}
	snapshot := func(p directoryPilot) map[string]map[string]json.RawMessage {
		t.Helper()
		epoch := appdirectory.DirectoryEpoch{Epoch: p.status(t, s).Epoch}
		var manifest appdirectory.DirectoryManifest
		appCall(t, s, p.app.AppCredential, "POST", "/directory/snapshots", epoch, &manifest, 200)
		var page struct {
			Items []struct {
				Person map[string]json.RawMessage `json:"person"`
			} `json:"items"`
		}
		n := uint32(0)
		appCall(t, s, p.app.AppCredential, "POST", "/directory/snapshots/page", appdirectory.DirectoryPageRequest{DirectoryEpoch: manifest.DirectoryEpoch, Page: &n}, &page, 200)
		people := map[string]map[string]json.RawMessage{}
		for _, row := range page.Items {
			var id string
			if json.Unmarshal(row.Person["person_id"], &id) == nil {
				people[id] = row.Person
			}
		}
		return people
	}
	authorized := snapshot(allowed)
	restricted := snapshot(peer)
	if string(authorized[member.id.String()]["hire_date"]) != `"2012-07-08"` || string(authorized[f.owner.ID.String()]["hire_date"]) != "null" ||
		restricted[member.id.String()] == nil || restricted[member.id.String()]["hire_date"] != nil {
		t.Fatal("snapshot did not distinguish the allowed value, allowed null and withheld field")
	}
	sync := func(p directoryPilot) {
		t.Helper()
		if err := p.node.SyncDirectory(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	assertDate := func(p directoryPilot, id uuid.UUID, date string) {
		t.Helper()
		if count(t, p.db, `SELECT COUNT(*) FROM open_auth_directory_person WHERE person_id=? AND COALESCE(CAST(hire_date AS CHAR),'')=?`, id.String(), date) != 1 {
			t.Fatalf("unexpected projected date for the generated member; expected %q", date)
		}
	}
	sync(allowed)
	sync(peer)
	assertDate(allowed, member.id, "2012-07-08")
	assertDate(allowed, f.owner.ID, "")
	assertDate(peer, member.id, "")
	peerSeq, mirrorEpoch := peer.status(t, s).Acked, allowed.status(t, s).Epoch
	if setMember.Version == "" {
		t.Fatal("hire date write returned no version")
	}
	p08HireDate(t, f, f.admin, uuid.Nil, member.id, "2016-03-30", detail.Version+1, "", 200)
	sync(allowed)
	sync(peer)
	assertDate(allowed, member.id, "2016-03-30")
	assertDate(peer, member.id, "")
	if peer.status(t, s).Acked != peerSeq {
		t.Fatal("an unprivileged mirror received an event for a date-only write")
	}
	configure(allowed.app.ID, "3", "complete", "mirror", false)
	if state := allowed.status(t, s); state.Ready || state.Epoch == mirrorEpoch {
		t.Fatal("field revocation did not invalidate the authorized snapshot")
	}
	sync(allowed)
	assertDate(allowed, member.id, "")
	configure(lookup.ID, "2", "partial", "lookup", false)
	var withheld map[string]json.RawMessage
	appCall(t, s, lookup.AppCredential, "POST", "/directory/lookup", identity, &withheld, 200)
	if _, exists := withheld["hire_date"]; exists {
		t.Fatal("precise lookup still disclosed the field after revocation")
	}
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/organizations/"+dept.String()+"/roster-visibility", "", map[string]any{
		"roster_open": true, "expected_version": "1", "reason": "Verify P07 open roster field isolation",
	}, nil, 200)
	var roster struct {
		Data []map[string]json.RawMessage `json:"data"`
	}
	requestJSON(t, member.browser, s.origin, "GET", "/v1/management/directory/"+dept.String()+"/open-members", "", nil, &roster, 200)
	if len(roster.Data) < 1 || len(roster.Data[0]) != 1 || roster.Data[0]["display_name"] == nil {
		t.Fatal("P07 same-base roster was not a name-only projection")
	}
	t.Log("A03 authorized snapshot and lookup, null and omission, isolated incremental stream, scope revocation and legacy shape")
}
