package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/gateway/webui"
)

func TestP07Browser(t *testing.T) {
	if os.Getenv("OPEN_AUTH_P04_BROWSER") != "1" {
		t.Skip("enable the console browser suite")
	}
	f := newM3Fixture(t)
	s := f.s
	other := createTestBase(t, s, f.admin, f.adminPassword, "P07 browser second base")
	org := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P07 browser department")
	subject := consolePerson(t, f, f.owner.Base, "P07 browser roster person")
	reader := consolePerson(t, f, f.owner.Base, "P07 browser independent reader")
	p06Member(t, f, org, subject.id)
	for index := range 50 {
		id, relation := uuid.New(), uuid.New()
		sqlExec(t, s.db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at)
			VALUES (?,?,?,?,'pending',UTC_TIMESTAMP(6))`, id[:], f.owner.Base[:], "p07-browser-"+id.String(), fmt.Sprintf("P07 roster name %02d", index))
		sqlExec(t, s.db, "INSERT INTO membership (id,account_id,org_id,started_at) VALUES (?,?,?,UTC_TIMESTAMP(6))", relation[:], id[:], org[:])
	}
	former := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P07 browser former department")
	var past operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/memberships/history", "", map[string]any{
		"acting_org_id": former, "account_id": subject.id, "valid_from": "2026-01-31T16:00:00Z", "valid_until": "2026-02-01T16:00:00Z",
		"reason": "P07 browser historical membership fixture",
	}, &past, 200)
	position, assignment := uuid.New(), uuid.New()
	sqlExec(t, s.db, "INSERT INTO position_entry (id,base_id,code,name) VALUES (?,?,'P07-HISTORY',?)",
		position[:], f.owner.Base[:], "历史样板职位（现名）")
	sqlExec(t, s.db, `INSERT INTO position_assignment (id,membership_id,position_id,assigned_name,valid_from,valid_until,recorded_at,actor_id,operation_id,reason)
		SELECT ?,membership_id,?,?,valid_from,valid_until,recorded_at,actor_id,operation_id,'P07 browser historical position'
		FROM membership_revision WHERE membership_id=?`, assignment[:], position[:], "历史样板职位", past.ID[:])
	app := f.register(t, "p07-browser-app")
	other.register(t, "p07-browser-peer")
	sqlExec(t, s.db, "UPDATE app_registration SET credential_expires_at='2037-01-01 00:00:00' WHERE id=?", app.ID[:])
	assertStatus(t, resourceRequest(t, http.DefaultClient, s.origin, "PUT", "/v2/application/branding/logo",
		app.AppCredential, `"0"`, uuid.NewString(), "image/png", samplePNG(t, 24)), 200)
	var cross operation.Result
	requestJSON(t, f.admin, s.origin, "POST", "/v1/management/accounts", "", map[string]string{
		"kind": "cross_base", "display_name": "P07 browser cross", "reason": "Generated cross-base account",
	}, &cross, 200)
	admin := p06Me(t, s, f.admin)
	crossPassword := setManagedPassword(t, f, newBrowser(t), cross.ID, "activate")
	event := uuid.New()
	sqlExec(t, s.db, `INSERT INTO audit_entry (id,occurred_at,retain_until,category,actor_id,action,outcome,result_code)
		VALUES (?,'2026-12-09 01:30:00','2027-12-09 01:30:00','business_write',?,'p07_fixed_time','success','OK')`, event[:], admin.ID[:])
	frontend, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "web", "frontend"))
	if err != nil {
		t.Fatal(err)
	}
	s.pages, err = webui.Open(filepath.Join(frontend, "dist"))
	if err != nil {
		t.Fatalf("build the frontend before browser acceptance: %v", err)
	}
	s.rebuild(t)
	input, err := json.Marshal(struct {
		Origin                      string `json:"origin"`
		Base, Organization, Subject uuid.UUID
		App                         uuid.UUID `json:"app"`
		Cross, Admin, Reader        consoleIdentity
	}{
		Origin: s.origin, Base: f.owner.Base, Organization: org, Subject: subject.id, App: app.ID,
		Cross:  consoleIdentity{Login: cross.Login, Password: crossPassword},
		Admin:  consoleIdentity{Login: "acceptance-admin", Password: f.adminPassword},
		Reader: reader,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(frontend, "scripts", "p07-console.mjs"))
	cmd.Stdin, cmd.Dir = bytes.NewReader(input), frontend
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("P07 browser acceptance: %v\n%s", err, output)
	}
	if count(t, s.db, "SELECT COUNT(*) FROM app_registration WHERE id=? AND close_at='2027-11-07 09:30:00'", app.ID[:]) != 1 {
		t.Fatal("the scheduled action did not preserve the selected UTC instant")
	}
	if ended := count(t, s.db, `SELECT COUNT(*) FROM position_assignment pa
		JOIN membership m ON m.id=pa.membership_id WHERE m.org_id=? AND m.account_id=? AND pa.valid_until IS NOT NULL`, org[:], subject.id[:]); ended != 2 {
		t.Fatalf("ended label assignments = %d, want 2", ended)
	}
	t.Log(string(output))
}
