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
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/gateway/webui"
)

func TestP08Browser(t *testing.T) {
	if os.Getenv("OPEN_AUTH_P04_BROWSER") != "1" {
		t.Skip("enable the console browser suite")
	}
	f := newM3Fixture(t)
	s := f.s
	dept := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P08 浏览器部门")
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
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.platform.RunNotifications(ctx) }()
	defer func() { cancel(); <-done }()
	input, err := json.Marshal(struct {
		Origin            string
		Admin             consoleIdentity
		Member            consoleIdentity
		Cross             consoleIdentity
		MemberID          uuid.UUID
		DepartmentID      uuid.UUID
		AdminAudit        uuid.UUID
		PermissionMessage uuid.UUID
		RegistrationIDs   []uuid.UUID
	}{
		Origin: s.origin, Admin: consoleIdentity{Login: "acceptance-admin", Password: f.adminPassword},
		Member: member, Cross: cross, MemberID: member.id, DepartmentID: dept, AdminAudit: adminAudit,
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
