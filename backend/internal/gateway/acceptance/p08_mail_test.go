package acceptance_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/credential"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
	"open-auth/internal/dbx"
)

func TestP08MailHandoff(t *testing.T) {
	f := newM3Fixture(t)
	s, ctx := f.s, t.Context()
	const address = "member@example.test"
	sqlExec(t, s.db, `INSERT INTO email_claim
		(normalized,display_email,kind,account_id,created_at,verified_at)
		VALUES (?,?,'bound',?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, address, address, f.owner.ID[:])
	next := func(t *testing.T) credential.MailJob {
		t.Helper()
		job, err := s.platform.Credentials.NextMail(ctx)
		if err != nil || job.ID == uuid.Nil {
			t.Fatalf("expected a due mail job: %v", err)
		}
		return job
	}
	queueNotice := func(t *testing.T) credential.MailJob {
		t.Helper()
		tx, err := dbx.Begin(ctx, s.db)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := s.platform.Credentials.QueueNotice(ctx, tx, uuid.New(), f.owner.ID, "account_frozen"); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return next(t)
	}
	assertNoSend := func(credential.DeliveryMail) error {
		t.Error("the job should not reach the SMTP handoff")
		return nil
	}
	assertState := func(t *testing.T, job credential.MailJob, expected string, attempts int, code string) {
		t.Helper()
		var state, result string
		var count int
		err := s.db.QueryRowContext(ctx, "SELECT state,attempts,COALESCE(last_error_code,'') FROM mail_delivery WHERE id=?", job.ID[:]).
			Scan(&state, &count, &result)
		if err != nil || state != expected || attempts != count || code != result {
			t.Fatalf("mail state %s, attempts %d, result %s: %v", state, count, result, err)
		}
	}

	job := queueNotice(t)
	err := s.platform.Credentials.DeliverMail(ctx, job, func(mail credential.DeliveryMail) error {
		if mail.Recipient != address {
			t.Fatalf("wrong recipient at handoff: %q", mail.Recipient)
		}
		tx, err := dbx.Begin(ctx, s.db)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var marker int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM account WHERE id=? FOR UPDATE SKIP LOCKED", f.owner.ID[:]).Scan(&marker)
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("email writers could take the account lock during SMTP handoff: %v", err)
		}
		return s.platform.Credentials.DeliverMail(ctx, job, assertNoSend)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.platform.Credentials.DeliverMail(ctx, job, assertNoSend); err != nil {
		t.Fatal(err)
	}
	assertState(t, job, "sent", 1, "")

	job = queueNotice(t)
	requestJSON(t, f.user, s.origin, "POST", "/v1/credentials/email-binding", "", map[string]string{
		"current_password": f.password,
	}, nil, 200)
	if err := s.platform.Credentials.DeliverMail(ctx, job, assertNoSend); err != nil {
		t.Fatal(err)
	}
	assertState(t, job, "cancelled", 0, "RECIPIENT_OR_ACTION_STALE")

	// Address-removal alerts are intentionally addressed to the previous mailbox.
	job = next(t)
	err = s.platform.Credentials.DeliverMail(ctx, job, func(mail credential.DeliveryMail) error {
		if mail.Recipient != address || !strings.Contains(mail.Subject, "邮箱更新") {
			t.Fatalf("expected the dedicated old-address notice, got %q", mail.Subject)
		}
		return errors.New("test transport unavailable")
	})
	if err != nil {
		t.Fatal(err)
	}
	assertState(t, job, "pending", 1, "SMTP_UNAVAILABLE")
	if err := s.platform.Credentials.DeliverMail(ctx, job, assertNoSend); err != nil {
		t.Fatal(err)
	}
}

type p08Mailpit struct {
	origin string
	client *http.Client
}

type p08Mail struct {
	ID, Subject string
}

func (m p08Mailpit) get(t *testing.T, path string, out any) {
	t.Helper()
	resp, err := m.client.Get(m.origin + path)
	if err != nil {
		t.Fatal("cannot reach the local Mailpit API", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(out) != nil {
		t.Fatal("unexpected response from Mailpit", resp.StatusCode)
	}
}

func (m p08Mailpit) messages(t *testing.T, address string) []p08Mail {
	t.Helper()
	var out struct{ Messages []p08Mail }
	m.get(t, "/api/v1/search?query="+url.QueryEscape("to:"+address), &out)
	return out.Messages
}

func p08Await(t *testing.T, condition func() bool, failure string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal(failure)
}

func (m p08Mailpit) find(t *testing.T, address, subject string) p08Mail {
	t.Helper()
	var out p08Mail
	p08Await(t, func() bool {
		for _, row := range m.messages(t, address) {
			if row.Subject == subject {
				out = row
				return true
			}
		}
		return false
	}, "Mailpit did not receive the expected message: "+subject)
	return out
}

func (m p08Mailpit) code(t *testing.T, address, subject string) string {
	t.Helper()
	var out struct{ Text string }
	m.get(t, "/api/v1/message/"+url.PathEscape(m.find(t, address, subject).ID), &out)
	match := regexp.MustCompile(`#code=([A-Za-z0-9_-]{43})`).FindStringSubmatch(out.Text)
	if len(match) != 2 {
		t.Fatal("the existing credential template omitted its action code")
	}
	return match[1]
}

func TestP08FormalMail(t *testing.T) {
	release := p06Release(t, "P08_CANDIDATE_RELEASE")
	ui, smtp := os.Getenv("P08_MAILPIT_URL"), os.Getenv("OPEN_AUTH_SMTP_ENDPOINT")
	if ui == "" || smtp == "" {
		t.Skip("provide the isolated Mailpit API URL and loopback SMTP endpoint")
	}
	mailURL, urlErr := url.Parse(ui)
	smtpHost, _, smtpErr := net.SplitHostPort(smtp)
	if urlErr != nil || mailURL.Scheme != "http" || !net.ParseIP(mailURL.Hostname()).IsLoopback() ||
		smtpErr != nil || !net.ParseIP(smtpHost).IsLoopback() {
		t.Fatal("Mailpit API and SMTP must use explicit loopback addresses")
	}
	mailpit := p08Mailpit{origin: strings.TrimRight(ui, "/"), client: &http.Client{Timeout: 3 * time.Second}}
	db := testDatabase(t)
	s, password := p08ReleaseServer(t, db)
	start := func(endpoint string) func() {
		origin, stop := p08Gateway(t, s, db, release, password, endpoint)
		restore := p06SwitchGateway(t, s, origin)
		return func() { stop(); restore() }
	}
	stop := start(smtp)
	admin := newBrowser(t)
	loginBrowser(t, admin, s.origin, p08ReleaseAdmin, password, nil)
	f := createTestBase(t, s, admin, password, "P08 Mailpit base")
	source := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P08 mail source")
	target := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P08 mail target")
	applicant := consolePerson(t, f, source, "P08 mail applicant")
	stale := consolePerson(t, f, source, "P08 outdated recipient")
	unbound := consolePerson(t, f, source, "P08 no verified email")
	unique := uuid.NewString()[:8]
	address := func(role string) string { return "p08-" + unique + "-" + role + "@example.test" }
	p06NewEmail(t, s, applicant.id, address("applicant"))
	p06NewEmail(t, s, stale.id, address("old"))
	var sourceMember uuid.UUID
	if err := db.QueryRow("SELECT id FROM membership WHERE account_id=? AND org_id=?", applicant.id[:], source[:]).Scan(&sourceMember); err != nil {
		t.Fatal(err)
	}
	createRequest := func() operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, applicant.browser, s.origin, "POST", "/v1/management/membership-requests", "", map[string]any{
			"kind": "transfer", "target_org_id": target, "old_membership_id": sourceMember, "reason": "Generated Mailpit transfer",
		}, &out, 200)
		return out
	}
	decide := func(actor *http.Client, id, org uuid.UUID, side, outcome, version, key string) operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, actor, s.origin, "POST", "/v1/management/requests/"+id.String()+"/decisions", key, map[string]any{
			"acting_org_id": org, "side": side, "decision": outcome, "expected_version": version, "reason": "P08 mail terminal-state fixture",
		}, &out, 200)
		return out
	}
	noMail := func(out operation.Result, state string) {
		t.Helper()
		if out.State != state || count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=?", out.Operation[:]) != 0 {
			t.Fatalf("unexpected formal notice in state %s", out.State)
		}
	}
	noMail(decide(f.user, createRequest().ID, source, "source", "reject", "1", ""), "rejected")
	noMail(decide(applicant.browser, createRequest().ID, uuid.Nil, "", "withdraw", "1", ""), "withdrawn")
	expiring := createRequest()
	sqlExec(t, db, `UPDATE approval_request SET created_at=TIMESTAMPADD(DAY,-8,UTC_TIMESTAMP(6)),expires_at=TIMESTAMPADD(DAY,-1,UTC_TIMESTAMP(6)) WHERE id=?`, expiring.ID[:])
	noMail(decide(f.user, expiring.ID, source, "source", "approve", "1", ""), "expired")
	transfer := createRequest()
	noMail(decide(f.user, transfer.ID, source, "source", "approve", "1", ""), "pending")

	status := func(person uuid.UUID, frozen bool, key, version string) operation.Result {
		t.Helper()
		if version == "" {
			version = fmt.Sprint(p08Member(t, f, f.admin, uuid.Nil, person).Version)
		}
		var out operation.Result
		requestJSON(t, f.admin, s.origin, "POST", memberEndpoint+person.String()+"/status", key, map[string]any{
			"frozen": frozen, "state": "active", "expected_version": version, "reason": "Generated account freeze",
		}, &out, 200)
		return out
	}
	stop()
	stop = start(p06LoopbackAddress(t))
	final := decide(f.user, transfer.ID, target, "target", "approve", "2", "p08-approval-final")
	if again := decide(f.user, transfer.ID, target, "target", "approve", "2", "p08-approval-final"); final.State != "approved" || final.Operation != again.Operation {
		t.Fatal("final approval failed or repeated its committed operation during SMTP outage")
	}
	freezeVersion := fmt.Sprint(p08Member(t, f, f.admin, uuid.Nil, applicant.id).Version)
	frozen := status(applicant.id, true, "p08-freeze", freezeVersion)
	if again := status(applicant.id, true, "p08-freeze", freezeVersion); again.Operation != frozen.Operation {
		t.Fatal("replaying the first freeze changed its receipt")
	}
	noMail(status(applicant.id, true, "", ""), "active")
	staleNotice := status(stale.id, true, "", "")
	missing := status(unbound.id, true, "", "")
	if count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=? AND state='cancelled' AND last_error_code='NO_VERIFIED_ADDRESS' AND recipient=''", missing.Operation[:]) != 1 ||
		count(t, db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND next_attempt_at IS NULL", frozen.Operation[:]) != 1 {
		t.Fatal("no-address state or freeze's station-inbox exception is missing")
	}
	for _, op := range []uuid.UUID{final.Operation, frozen.Operation, staleNotice.Operation} {
		p08Await(t, func() bool {
			return count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=? AND state='pending' AND attempts>0 AND last_error_code='SMTP_UNAVAILABLE'", op[:]) == 1
		}, "SMTP outage did not leave a recoverable mail task")
	}
	requestJSON(t, applicant.browser, s.origin, "GET", personalAudit, "", nil, nil, 401)
	if count(t, db, "SELECT COUNT(*) FROM membership WHERE org_id=? AND account_id=? AND live_slot=1", target[:], applicant.id[:]) != 1 {
		t.Fatal("final approval did not apply the membership change during SMTP outage")
	}
	status(stale.id, false, "", "")
	stop()
	stop = start(smtp)
	loginBrowser(t, stale.browser, s.origin, stale.Login, stale.Password, nil)
	requestJSON(t, stale.browser, s.origin, "POST", "/v1/credentials/email-verifications", "", map[string]string{
		"email": address("new"), "current_password": stale.Password,
	}, nil, 200)
	requestJSON(t, stale.browser, s.origin, "POST", "/v1/credentials/email-binding", "", map[string]string{
		"email": address("new"), "current_password": stale.Password, "verification_code": mailpit.code(t, address("new"), "OpenAuth 邮箱验证"),
	}, nil, 200)
	// Make the failed jobs due. The production worker still checks binding version and address before it sends.
	sqlExec(t, db, "UPDATE mail_delivery SET next_attempt_at=UTC_TIMESTAMP(6) WHERE operation_id IN (?,?,?) AND state='pending'",
		final.Operation[:], frozen.Operation[:], staleNotice.Operation[:])
	mailpit.find(t, address("applicant"), "OpenAuth 审批通过通知")
	mailpit.find(t, address("applicant"), "OpenAuth 账号冻结通知")
	p08Await(t, func() bool {
		return count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=? AND state='cancelled' AND last_error_code='RECIPIENT_OR_ACTION_STALE'", staleNotice.Operation[:]) == 1
	}, "email rebind did not cancel the pending notice for the retired verified address")
	for _, row := range mailpit.messages(t, address("old")) {
		if row.Subject == "OpenAuth 账号冻结通知" {
			t.Fatal("an outdated recipient received a freeze notice")
		}
	}
	var receipt platform.OperationStatus
	requestJSON(t, admin, s.origin, "GET", "/v1/management/operations/"+frozen.Operation.String(), "", nil, &receipt, 200)
	if receipt.Delivery == nil || len(receipt.Delivery.Mail) != 1 || receipt.Delivery.Mail[0].State != "sent" || receipt.Delivery.Mail[0].Code != "" {
		t.Fatal("delivery receipt did not show safe final SMTP disposition")
	}
	var controlled, changed operation.Result
	requestJSON(t, f.user, s.origin, "POST", memberEndpoint+stale.id.String()+"/credential-actions", "", map[string]any{
		"acting_org_id": source, "purpose": "change", "channel": "email", "email": address("controlled"),
		"identity_verified": true, "current_password": f.password, "reason": "Generated controlled email change",
	}, &controlled, 200)
	requestJSON(t, newBrowser(t), s.origin, "POST", "/v1/credentials/email-actions/redeem", "", map[string]string{
		"action_code": mailpit.code(t, address("controlled"), "OpenAuth 确认新邮箱"),
	}, &changed, 200)
	loginBrowser(t, stale.browser, s.origin, stale.Login, stale.Password, nil)
	var detail platform.MemberAuditEntry
	requestJSON(t, stale.browser, s.origin, "GET", personalAudit+"/"+p08Activity(t, f, changed.Operation, stale.id).String(), "", nil, &detail, 200)
	if len(detail.Changes) != 1 || detail.Changes[0].Action != "redeem_change" || detail.Changes[0].Before == nil ||
		detail.Changes[0].After == nil || *detail.Changes[0].Before != "***@example.test" || *detail.Changes[0].After != "***@example.test" {
		t.Fatal("controlled email change audit did not present masked before and after values")
	}

	public := newBrowser(t)
	const registerMail = "OpenAuth 注册申请通过及账号激活"
	requestJSON(t, public, s.origin, "POST", "/v1/registration/email-verifications", "", map[string]string{"email": address("register")}, nil, 202)
	var registration operation.Result
	requestJSON(t, public, s.origin, "POST", "/v1/registration/requests", "", map[string]any{
		"organization_id": target, "display_name": "P08 registered employee", "verification_code": mailpit.code(t, address("register"), "OpenAuth 邮箱验证"),
	}, &registration, 202)
	approved := decide(f.user, registration.ID, target, "target", "approve", "1", "")
	if count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=? AND template_key='registration_approved'", approved.Operation[:]) != 1 ||
		count(t, db, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id=?", approved.Operation[:]) != 1 {
		t.Fatal("registration produced more than one approval notice")
	}
	var registeredID uuid.UUID
	if err := db.QueryRow("SELECT subject_id FROM approval_request WHERE id=?", registration.ID[:]).Scan(&registeredID); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT COUNT(*) FROM account WHERE id=? AND state='pending' AND hire_date=DATE(TIMESTAMPADD(HOUR,8,created_at))", registeredID[:]) != 1 {
		t.Fatal("registered pending member was missing the default hire date")
	}
	activation := mailpit.code(t, address("register"), registerMail)
	const revisedDate = "2019-04-15"
	p08HireDate(t, f, f.admin, uuid.Nil, registeredID, revisedDate, p08Member(t, f, f.admin, uuid.Nil, registeredID).Version, "", 200)
	newPassword := testSecret(24)
	credentials := map[string]string{"action_code": activation, "new_password": newPassword}
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/actions/redeem", "", credentials, nil, 200)
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/actions/redeem", "", credentials, nil, 400)
	loginBrowser(t, public, s.origin, approved.Login, newPassword, nil)
	var view profile.View
	requestJSON(t, public, s.origin, "GET", "/v1/profile", "", nil, &view, 200)
	var log platform.Page[platform.MemberAuditEntry]
	requestJSON(t, public, s.origin, "GET", personalAudit+"?category=approval", "", nil, &log, 200)
	if view.HireDate == nil || *view.HireDate != revisedDate || len(log.Data) != 2 {
		t.Fatal("original emailed activation did not preserve the edited date and linked registration history")
	}
	stop()
	// Restore a backup taken after SMTP acceptance. Sending and inbox workers resume from the recorded delivery state.
	backup := databaseAtBaseline(t, "001_organization.sql")
	copyP06Database(t, db, backup)
	restoredOrigin, stopRestored := p08Gateway(t, s, backup, release, password, smtp)
	defer stopRestored()
	p06SwitchGateway(t, s, restoredOrigin)
	if count(t, backup, "SELECT COUNT(*) FROM mail_delivery WHERE operation_id IN (?,?) AND state='sent'", final.Operation[:], frozen.Operation[:]) != 2 {
		t.Fatal("restored work did not preserve accepted mail states")
	}
	if received := mailpit.messages(t, address("applicant")); len(received) != 2 {
		t.Fatal("Mailpit received duplicates after retry or restart")
	}
	t.Log("A01/A07/A09/A10 Mailpit delivered freeze, approved application and combined registration activation, and skipped stale or unverified addresses. SMTP outage, retry, rebind, repeat request and restore were verified.")
}
