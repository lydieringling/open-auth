package acceptance_test

import (
	"bytes"
	"context"
	"database/sql"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"net/http"
	"open-auth/internal/authenticator/profile"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
)

// A paired local release test. Both executables use the same issuer and keys.
// The business database has its own backup and no OpenAuth account tables.
func TestP11Baseline16Cutover(t *testing.T) {
	old := p06Release(t, "P11_BASELINE16_RELEASE")
	candidate := p06Release(t, "P11_CANDIDATE_RELEASE")
	db := databaseAtBaseline(t, "027_personnel.sql")
	business := databaseAtBaseline(t, "001_organization.sql")
	installP07BusinessSQL(t, business, filepath.Join(old, "backend", "appdirectory", "schema.sql"))
	s, password := p08ReleaseServer(t, db)
	rejectMix := func(bin string, db *sql.DB) {
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		defer cancel()
		cmd, _ := p06ServeCommand(t, ctx, s, db, bin, p08ReleaseAdmin, password)
		raw, e := cmd.CombinedOutput()
		if e == nil || ctx.Err() != nil || !bytes.Contains(raw, []byte("unexpected MySQL schema baseline version")) {
			t.Fatal("mixed gateway and schema did not fail the baseline check")
		}
	}
	rejectMix(candidate, db)
	origin, stop := p08Gateway(t, s, db, old, password, "")
	restore := p06SwitchGateway(t, s, origin)
	admin := newBrowser(t)
	loginBrowser(t, admin, s.origin, p08ReleaseAdmin, password, nil)
	f := createTestBase(t, s, admin, password, "P11 cutover")
	var pending, activation operation.Result
	requestJSON(t, f.user, s.origin, "POST", "/v1/management/accounts", "", map[string]any{"acting_org_id": f.owner.Base, "display_name": "Migration member", "reason": "P11 cutover"}, &pending, 200)
	requestJSON(t, f.user, s.origin, "POST", memberEndpoint+pending.ID.String()+"/credential-actions", "", map[string]any{"acting_org_id": f.owner.Base, "purpose": "activate", "channel": "in_person", "identity_verified": true, "current_password": f.password, "reason": "P11 cutover"}, &activation, 200)
	app := f.register(t, "p11-cutover")
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"sync_display_name": true, "sync_employee_number": true, "member_sharing": map[string]any{"profile_events": true}}, 200)
	appCallAt(t, s.origin, "/v2/application", app.AppCredential, "GET", "/directory/status", nil, nil, 200)
	sqlExec(t, business, `INSERT INTO open_auth_directory_person(registration_id,issuer,subject,person_id,display_name,state,frozen,hire_date)
 VALUES(?,?,?,?,?,'active',0,'2020-01-01')`, app.ID.String(), s.origin, f.owner.ID.String(), f.owner.ID.String(), "Old replica")
	stop()
	restore()
	backup := databaseAtBaseline(t, "001_organization.sql")
	businessBackup := databaseAtBaseline(t, "001_organization.sql")
	copyP06Database(t, db, backup)
	copyP06Database(t, business, businessBackup)
	installP07BusinessSQL(t, db, filepath.Join("..", "..", "..", "..", "schemas", "mysql", "migrations", "p11_preflight.sql"))
	for range 2 {
		applyMigration(t, db, "027_personnel.sql")
	}
	rejectMix(candidate, db)
	for range 2 {
		applyMigration(t, db, "028_personnel_review.sql")
	}
	installP07BusinessSQL(t, business, filepath.Join("..", "..", "..", "appdirectory", "upgrade-p11.sql"))
	if count(t, business, "SELECT COUNT(*) FROM open_auth_directory_person") != 0 || count(t, business, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name IN ('open_auth_directory_person','open_auth_directory_relation') AND (column_name='hire_date' OR column_name LIKE 'position%')") != 0 {
		t.Fatal("old projection survived upgrade")
	}
	rejectMix(old, db)
	newOrigin, stopNew := p08Gateway(t, s, db, candidate, password, "")
	undo := p06SwitchGateway(t, s, newOrigin)
	if p06Me(t, s, f.user).ID != f.owner.ID {
		t.Fatal("identity changed")
	}
	appCallAt(t, s.origin, "/v2/application", app.AppCredential, "GET", "/directory/status", nil, nil, 404)
	var status application.StreamResult
	appCall(t, s, app.AppCredential, "GET", "/streams/platform_profile/status", nil, &status, 200)
	if !status.Ready || strings.Join(status.Policy.Read, ",") != "display_name" || len(status.Policy.Subscribe) != 0 {
		t.Fatal("retired grants not pruned")
	}
	fresh := newBrowser(t)
	requestJSON(t, fresh, s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{"action_code": activation.Action, "new_password": testSecret(24)}, nil, 200)
	if count(t, db, "SELECT COUNT(*) FROM personnel_root") != 0 || count(t, db, "SELECT COUNT(*) FROM personnel_candidate WHERE person_id=? AND source_kind='employment'", pending.ID[:]) != 1 {
		t.Fatal("default date promoted or missing")
	}
	f.lifecycle(t, app.ID, "", "pause", "2", nil, 200)
	if count(t, db, "SELECT COUNT(*) FROM app_registration WHERE id=? AND state='paused'", app.ID[:]) != 1 {
		t.Fatal("cutover pause failed")
	}
	stopNew()
	undo()
	// Replay the post-cutover denial before starting the old gateway. Invalidate
	// pre-restore sessions and the already redeemed action by recovery generation.
	sqlExec(t, backup, "UPDATE app_registration SET state='paused', version=version+1 WHERE id=?", app.ID[:])
	sqlExec(t, backup, "UPDATE recovery_state SET generation=generation+1,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1")
	rollback, stopRollback := p08Gateway(t, s, backup, old, password, "")
	defer stopRollback()
	p06SwitchGateway(t, s, rollback)
	requestJSON(t, f.user, s.origin, "GET", "/v1/management/me", "", nil, nil, 401)
	requestJSON(t, newBrowser(t), s.origin, "POST", "/v1/credentials/actions/redeem", "", map[string]string{"action_code": activation.Action, "new_password": testSecret(24)}, nil, 400)
	restored := newBrowser(t)
	loginBrowser(t, restored, s.origin, f.login, f.password, nil)
	if p06Me(t, s, restored).ID != f.owner.ID || count(t, backup, "SELECT COUNT(*) FROM app_registration WHERE id=? AND state='paused'", app.ID[:]) != 1 || count(t, businessBackup, "SELECT COUNT(*) FROM open_auth_directory_person WHERE hire_date IS NOT NULL") != 1 {
		t.Fatal("paired rollback verification failed")
	}
	assertStatus(t, resourceRequest(t, newBrowser(t), s.origin, http.MethodGet, "/manual", "", "", "", "", nil), 200)
	t.Log("baseline 16 through 18, mixed versions, preflight, repeated migration, active credential action, directory purge and rollback with denial replay passed")
}

// Run only against the opt-in loopback Compose fixture. Archive the paired
// stores while quiescent and restore to two new, test-owned database names.
func p11RestoreFiles(t *testing.T, s *testServer, source *mongo.Database, release string) {
	project := os.Getenv("OPEN_AUTH_TEST_COMPOSE_PROJECT")
	if project == "" {
		t.Skip("set OPEN_AUTH_TEST_COMPOSE_PROJECT to restore the isolated pair")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	container, e := exec.CommandContext(ctx, "docker", "ps", "-q", "--filter", "label=com.docker.compose.project="+project, "--filter", "label=com.docker.compose.service=mongo").Output()
	if e != nil || len(strings.Fields(string(container))) != 1 {
		t.Fatal("missing test mongo")
	}
	svc := strings.TrimSpace(string(container))
	backup := databaseAtBaseline(t, "001_organization.sql")
	copyP06Database(t, s.db, backup)
	target := source.Client().Database("open_auth_it_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	defer func() {
		if e := target.Drop(t.Context()); e != nil {
			t.Error(e)
		}
	}()
	archive, e := exec.CommandContext(ctx, "docker", "exec", svc, "sh", "-c", `exec mongodump --quiet --username "$MONGO_INITDB_ROOT_USERNAME" --password "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --archive --db "$1"`, "mongodump", source.Name()).Output()
	if e != nil || len(archive) == 0 {
		t.Fatal("isolated mongodump failed")
	}
	restore := exec.CommandContext(ctx, "docker", "exec", "-i", svc, "sh", "-c", `exec mongorestore --quiet --username "$MONGO_INITDB_ROOT_USERNAME" --password "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin --archive --nsFrom "$1.*" --nsTo "$2.*"`, "mongorestore", source.Name(), target.Name())
	restore.Stdin = bytes.NewReader(archive)
	if e = restore.Run(); e != nil {
		t.Fatal("isolated mongorestore failed", e)
	}
	check := func(ok bool) {
		cmd, _ := p06ServeCommand(t, ctx, s, backup, release, p08ReleaseAdmin, testSecret(24))
		cmd.Args = []string{cmd.Path, "verify-personnel-files", "-config", p06ConfigPath(t)}
		cmd.Env = append(cmd.Env, "OPEN_AUTH_MONGO_DATABASE="+target.Name())
		raw, e := cmd.CombinedOutput()
		if (e == nil) != ok || ok && !bytes.Contains(raw, []byte("Personnel files verified: 1")) || !ok && !bytes.Contains(raw, []byte("missing or corrupt")) {
			t.Fatal("unexpected document verification result", e)
		}
	}
	check(true)
	files := profile.NewAvatars(target)
	other := testDatabase(t)
	if _, e = files.VerifyDocuments(ctx, other); e == nil {
		t.Fatal("wrong database pair accepted")
	}
	if _, e = target.Collection("personnel_blob").DeleteOne(ctx, bson.M{}); e != nil {
		t.Fatal(e)
	}
	check(false)
}
