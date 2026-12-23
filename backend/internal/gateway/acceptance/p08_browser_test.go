package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/gateway/webui"
)

func TestP08Browser(t *testing.T) {
	if os.Getenv("OPEN_AUTH_P04_BROWSER") != "1" {
		t.Skip("enable the console browser suite")
	}
	f := newM3Fixture(t)
	s := f.s
	manager := consolePerson(t, f, f.owner.Base, "P11 部门管理员")
	dept := p06Organization(t, f, f.owner.Base, manager.id, "department", "P08 浏览器部门")
	member := consolePerson(t, f, dept, "P08 浏览器成员")
	admin := p06Me(t, s, f.admin)
	var adminProfile operation.Result
	requestJSON(t, f.admin, s.origin, "PATCH", "/v1/profile/display-name", "", map[string]string{
		"display_name": "P08 管理员本人资料", "expected_version": fmt.Sprint(admin.Version),
	}, &adminProfile, 200)
	adminAudit := p08Activity(t, f, adminProfile.Operation, admin.ID)
	regs := p08SameNameApps(t, f, "P08 同名登记", "p08-browser-first", "p08-browser-second")
	p06Member(t, f, f.owner.Base, member.id)
	p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })
	var inbox platform.Page[platform.Message]
	requestJSON(t, member.browser, s.origin, "GET", personalMessages, "", nil, &inbox, 200)
	if len(inbox.Data) != 1 || len(inbox.Data[0].Changes) != 3 {
		t.Fatal("expected a single message covering the membership and both applications")
	}
	permissionMessage := inbox.Data[0].ID
	requestJSON(t, member.browser, s.origin, "POST", personalMessages+"/"+permissionMessage.String()+"/read", "", struct{}{}, nil, 200)
	cross := p08CrossBase(t, f)
	version := p08Member(t, f, f.admin, uuid.Nil, cross.id).Version
	requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+cross.id.String()+"/display-name", "", map[string]string{
		"display_name": "P08 跨基地资料", "expected_version": fmt.Sprint(version), "reason": "Browser fixture",
	}, nil, 200)
	for _, state := range []string{"disabled", "active"} {
		version = p08Member(t, f, f.admin, uuid.Nil, cross.id).Version
		requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+cross.id.String()+"/status", "", map[string]string{
			"state": state, "expected_version": fmt.Sprint(version), "reason": "Cross-base account recovery fixture",
		}, nil, 200)
	}
	sqlExec(t, s.db, `INSERT INTO audit_entry (id, occurred_at, retain_until, category, action, outcome, result_code)
		WITH RECURSIVE rows_to_insert (n) AS (SELECT 1 UNION ALL SELECT n+1 FROM rows_to_insert WHERE n<51)
		SELECT UUID_TO_BIN(UUID()), UTC_TIMESTAMP(6), DATE_ADD(UTC_TIMESTAMP(6), INTERVAL 365 DAY),
			'business_write', 'p09_audit_page_fixture', 'success', 'OK' FROM rows_to_insert`)
	frontend, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "web", "frontend"))
	if err != nil {
		t.Fatal(err)
	}
	s.pages, err = webui.Open(filepath.Join(frontend, "dist"))
	if err != nil {
		t.Fatalf("build the frontend before P08 browser acceptance: %v", err)
	}
	s.rebuild(t)
	p11EmploymentFixture := issueHRFixture(t, f, true)
	p11EmploymentFixture.employment(t, f, member.id, "2018-06-07")
	// The personnel query APIs use sealed cursors with fixed 50-row batches.
	// Seed inert, unverified accounts and completed requests in the isolated
	// acceptance database to exercise the browser across that boundary without
	// publishing extra notifications or review tasks. Live mutations are tested
	// separately against the active member and the actual HR grants above.
	const paginationRows = 51
	for i := 1; i <= paginationRows; i++ {
		id := uuid.New()
		sqlExec(t, s.db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at)
 VALUES (?,?,?,?,'pending',UTC_TIMESTAMP(6))`, id[:], f.owner.Base[:], fmt.Sprintf("p11-page-%02d", i), fmt.Sprintf("P11 page candidate %02d", i))
		in := proposal(id, personnel.Fact{ID: uuid.New(), Kind: "employment", From: "2018-06-07"})
		in.Base = f.owner.Base
		in.Grant = p11EmploymentFixture.editID
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		sqlExec(t, s.db, `INSERT INTO personnel_request (id,base_id,person_id,applicant,proposal,state,version,effective_at,expires_at,decided_at)
 VALUES (?,?,?,?,?,'withdrawn',2,?,TIMESTAMPADD(DAY,14,UTC_TIMESTAMP(6)),UTC_TIMESTAMP(6))`,
			in.ID[:], in.Base[:], id[:], p11EmploymentFixture.editor.id[:], raw, in.Effective.UTC())
	}
	var position operation.Result
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/organizations/"+f.owner.Base.String()+"/positions", "", map[string]any{
		"code": "P11-FIX", "name": "P11 operator", "enabled": true, "reason": "P11 browser appointment fixture",
	}, &position, 200)
	delegatee := consolePerson(t, f, f.owner.Base, "P11 Delegated member")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.platform.RunNotifications(ctx) }()
	defer func() { cancel(); <-done }()
	input, err := json.Marshal(struct {
		Origin            string
		Admin             consoleIdentity
		Owner             consoleIdentity
		Delegatee         consoleIdentity
		Editor            consoleIdentity
		Reviewer          consoleIdentity
		Manager           consoleIdentity
		Member            consoleIdentity
		Cross             consoleIdentity
		MemberID          uuid.UUID
		BaseID            uuid.UUID
		DelegateeID       uuid.UUID
		DepartmentID      uuid.UUID
		PositionID        uuid.UUID
		EditorGrantID     uuid.UUID
		PaginationRows    int
		AdminAudit        uuid.UUID
		PermissionMessage uuid.UUID
		RegistrationIDs   []uuid.UUID
	}{
		Origin: s.origin, Admin: consoleIdentity{Login: "acceptance-admin", Password: f.adminPassword},
		Owner: consoleIdentity{Login: f.login, Password: f.password}, Delegatee: delegatee, BaseID: f.owner.Base, DelegateeID: delegatee.id,
		Reviewer: p11EmploymentFixture.reviewer, Editor: p11EmploymentFixture.editor, Manager: manager,
		Member: member, Cross: cross, MemberID: member.id, DepartmentID: dept, PositionID: position.ID, AdminAudit: adminAudit,
		EditorGrantID: p11EmploymentFixture.editID, PaginationRows: paginationRows,
		PermissionMessage: permissionMessage, RegistrationIDs: []uuid.UUID{regs[0].ID, regs[1].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", filepath.Join(frontend, "scripts", "p08-console.mjs"))
	cmd.Stdin, cmd.Dir = bytes.NewReader(input), frontend
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("P08 browser acceptance: %v\n%s", err, output)
	}
	t.Log(string(output))
}
