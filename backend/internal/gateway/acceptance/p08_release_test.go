package acceptance_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/directorypilot"
)

const p08Migration = "022_member_information.sql"
const p08ReleaseAdmin = "p08-release-admin"

func p08ReleaseServer(t *testing.T, db *sql.DB) (*testServer, string) {
	t.Helper()
	s := startTestServer(t, "p08-release", db)
	s.settings.OIDC.PlatformClientID, s.settings.OIDC.PlatformAudience = "open-auth-platform", "open-auth-platform-api"
	s.rebuild(t)
	password := testSecret(24)
	if err := s.platform.Sessions.Initialize(t.Context(), 1, p08ReleaseAdmin, "", password); err != nil {
		t.Fatal(err)
	}
	return s, password
}

func p08Gateway(t *testing.T, s *testServer, db *sql.DB, release, password, smtp string) (string, func()) {
	t.Helper()
	cmd, origin := p06ServeCommand(t, t.Context(), s, db, release, p08ReleaseAdmin, password)
	if smtp != "" {
		cmd.Env = append(cmd.Env, "OPEN_AUTH_SMTP_ENDPOINT="+smtp)
	}
	done, output, stop := startP06Process(t, cmd)
	waitForP06Release(t, origin+"/health/ready", http.StatusOK, done, output)
	return origin, stop
}

func TestP08Baseline11UpgradeRollback(t *testing.T) {
	baseline := p06Release(t, "P08_BASELINE11_RELEASE")
	candidate := p06Release(t, "P08_CANDIDATE_RELEASE")
	db, business := databaseAtBaseline(t, p08Migration), databaseAtBaseline(t, "001_organization.sql")
	s, password := p08ReleaseServer(t, db)
	previousOrigin, stopPrevious := p08Gateway(t, s, db, baseline, password, "")
	restoreHTTP := p06SwitchGateway(t, s, previousOrigin)
	admin := newBrowser(t)
	loginBrowser(t, admin, s.origin, p08ReleaseAdmin, password, nil)
	f := createTestBase(t, s, admin, password, "P08 baseline 11 base")
	regular := consolePerson(t, f, f.owner.Base, "P08 legacy employee")
	cross := p08CrossBase(t, f)
	var pending operation.Result
	requestJSON(t, admin, s.origin, "POST", "/v1/management/accounts", "", map[string]any{
		"acting_org_id": f.owner.Base, "display_name": "P08 legacy pending employee", "reason": "Verify pending rows are migrated",
	}, &pending, 200)
	sqlExec(t, db, "UPDATE account SET created_at='2026-01-31 16:01:00' WHERE id=?", regular.id[:])
	sqlExec(t, db, "UPDATE account SET created_at='2026-01-31 15:59:00' WHERE id=?", pending.ID[:])
	var recorded operation.Result
	requestJSON(t, regular.browser, s.origin, "PATCH", "/v1/profile/display-name", "", map[string]any{
		"display_name": "P08 legacy profile edited", "expected_version": fmt.Sprint(p06Me(t, s, regular.browser).Version),
	}, &recorded, 200)
	unknown := uuid.New()
	sqlExec(t, db, `INSERT INTO audit_entry(id,occurred_at,retain_until,category,actor_id,action,outcome,result_code,operation_id,safe_details)
		VALUES (?,UTC_TIMESTAMP(6),TIMESTAMPADD(DAY,365,UTC_TIMESTAMP(6)),'business_write',?,'grant','success','OK',?,JSON_OBJECT('internal','old private field'))`,
		unknown[:], f.owner.ID[:], unknown[:])
	app := f.register(t, "p08-rollback-app")
	for _, path := range []string{"appinbox.sql", "appdirectory.sql", "pilot.sql"} {
		installP07BusinessSQL(t, business, filepath.Join(baseline, "schema", path))
	}
	stopPrevious()
	restoreHTTP()
	backup, businessBackup := databaseAtBaseline(t, "001_organization.sql"), databaseAtBaseline(t, "001_organization.sql")
	copyP06Database(t, db, backup)
	copyP06Database(t, business, businessBackup)

	applyMigration(t, db, p08Migration)
	applyMigration(t, db, subjectAvatarMigration)
	upgrade := filepath.Join("..", "..", "..", "appdirectory", "upgrade-p08.sql")
	installP07BusinessSQL(t, business, upgrade)
	installP07BusinessSQL(t, business, upgrade)
	newOrigin, stopNew := p08Gateway(t, s, db, candidate, password, "")
	restoreHTTP = p06SwitchGateway(t, s, newOrigin)
	if p06Me(t, s, regular.browser).ID != regular.id ||
		count(t, db, "SELECT COUNT(*) FROM account WHERE id=? AND hire_date='2026-02-01'", regular.id[:]) != 1 ||
		count(t, db, "SELECT COUNT(*) FROM account WHERE id=? AND state='pending' AND hire_date='2026-01-31'", pending.ID[:]) != 1 ||
		count(t, db, "SELECT COUNT(*) FROM account WHERE id=? AND hire_date IS NULL", cross.id[:]) != 1 ||
		count(t, db, "SELECT COUNT(*) FROM account a JOIN system_admin s ON a.id=s.account_id WHERE a.hire_date IS NULL") != 1 {
		t.Fatal("upgrade did not preserve the account or compute the UTC+08:00 date boundary")
	}
	oldEvent := p08Activity(t, f, recorded.Operation, regular.id)
	requestJSON(t, regular.browser, s.origin, "GET", personalAudit+"/"+oldEvent.String(), "", nil, nil, 200)
	var earlier platform.Page[platform.MemberAuditEntry]
	requestJSON(t, f.user, s.origin, "GET", personalAudit+"?category=approval", "", nil, &earlier, 200)
	if len(earlier.Data) < 2 || count(t, db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=?", unknown[:]) != 0 ||
		count(t, db, "SELECT COUNT(*) FROM member_activity WHERE operation_id=? AND next_attempt_at IS NOT NULL", recorded.Operation[:]) != 0 {
		t.Fatal("historical participants, suppression or unknown attribution was incorrect")
	}
	p08HireDate(t, f, admin, uuid.Nil, regular.id, "2011-08-09", p06Me(t, s, regular.browser).Version, "", 200)
	// The original executable consumes the same v2 stream into a baseline 11 business schema.
	legacyConsumer := databaseAtBaseline(t, "001_organization.sql")
	for _, path := range []string{"appinbox.sql", "appdirectory.sql", "pilot.sql"} {
		installP07BusinessSQL(t, legacyConsumer, filepath.Join(baseline, "schema", path))
	}
	mirror := f.register(t, "p08-legacy-mirror")
	requestJSON(t, admin, s.origin, "POST", "/v1/management/registrations/"+mirror.ID.String()+"/directory", "", map[string]any{
		"mapping_mode": "partial", "permission": "mirror", "local_accounts": "maintenance", "include_hire_date": true,
		"expected_version": "1", "reason": "Verify optional fields with the original P07 consumer",
	}, nil, 200)
	_, stopLegacyConsumer := startP06OriginalPilot(t, baseline, legacyConsumer, directorypilot.Config{
		Issuer: s.origin, Preset: directorypilot.Production, Instance: "p08-legacy-mirror", Registration: mirror.ID,
		ClientID: "m3-p08-legacy-mirror", ClientSecret: mirror.OIDCSecret, Credential: mirror.AppCredential,
		Maintainer: "compatibility-maintainer", MaintainerPassword: testSecret(24),
	})
	p08Await(t, func() bool {
		return count(t, legacyConsumer, "SELECT COUNT(*) FROM open_auth_directory_person WHERE person_id=?", regular.id.String()) == 1
	}, "the real baseline 11 directory consumer did not install the snapshot with optional dates")
	p08HireDate(t, f, admin, uuid.Nil, regular.id, "2011-08-10", p06Me(t, s, regular.browser).Version, "", 200)
	p08Await(t, func() bool {
		return count(t, db, "SELECT COUNT(*) FROM app_directory WHERE registration_id=? AND ready AND ack_seq>=1", mirror.ID[:]) == 1
	}, "the baseline 11 consumer did not acknowledge the optional-date increment")
	stopLegacyConsumer()
	stopNew()
	restoreHTTP()
	applyMigration(t, db, p08Migration)
	applyMigration(t, db, subjectAvatarMigration)
	if count(t, db, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 13 ||
		count(t, db, "SELECT COUNT(*) FROM account WHERE id=? AND hire_date='2011-08-10'", regular.id[:]) != 1 {
		t.Fatal("resuming migration overwrote a custom hire date or changed the baseline")
	}

	sqlExec(t, backup, "UPDATE recovery_state SET generation=generation+1,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1")
	oldOrigin, stopRestored := p08Gateway(t, s, backup, baseline, password, "")
	defer stopRestored()
	p06SwitchGateway(t, s, oldOrigin)
	requestJSON(t, regular.browser, s.origin, "GET", "/v1/management/me", "", nil, nil, 401)
	restored := newBrowser(t)
	loginBrowser(t, restored, s.origin, regular.Login, regular.Password, nil)
	if p06Me(t, s, restored).ID != regular.id ||
		count(t, backup, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 11 ||
		count(t, businessBackup, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='open_auth_directory_person' AND column_name='hire_date'") != 0 {
		t.Fatal("the baseline 11 platform and business schema could not be restored together")
	}
	appCall(t, s, app.AppCredential, "GET", "/status", nil, nil, 200)
	assertStatus(t, resourceRequest(t, newBrowser(t), s.origin, http.MethodGet, "/manual", "", "", "", "", nil), 200)
	t.Log("A01/A03/A07/A10 baseline 11 gateway, frontend and directory consumer, UTC+08:00 backfill and historical links, repeat migration, paired restore and fresh session")
}
