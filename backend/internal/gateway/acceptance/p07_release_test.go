package acceptance_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"open-auth/appdirectory"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/directorypilot"
)

func TestP07UnclassifiedMigration(t *testing.T) {
	db := databaseAtBaseline(t, p07Migration)
	id, base := uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','P07 migration base','active')", base[:])
	sqlExec(t, db, "INSERT INTO app_registration (id,app_key,name,base_id,state,ttl_seconds) VALUES (?,'p07-legacy','Legacy',?,'paused',86400)", id[:], base[:])
	sqlExec(t, db, `INSERT INTO app_directory (registration_id,preset,root_ids,local_accounts,epoch)
		VALUES (?,'legacy',JSON_ARRAY(),'disabled',?)`, id[:], uuid.Nil[:])
	ddl, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "schemas", "mysql", p07Migration))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	statements := strings.SplitN(string(ddl), ";", 3)
	if _, err := conn.ExecContext(t.Context(), statements[0]); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(t.Context(), statements[1]); err == nil {
		conn.Close()
		t.Fatal("the upgrade accepted an unclassified live registration")
	}
	_, _ = conn.ExecContext(t.Context(), "DROP TEMPORARY TABLE p07_mapping_preflight")
	conn.Close()
	if count(t, db, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 10 ||
		count(t, db, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='account' AND column_name='time_zone'") != 0 {
		t.Fatal("failed preflight changed the platform schema")
	}
	sqlExec(t, db, "UPDATE app_registration SET state='closed' WHERE id=?", id[:])
	applyMigration(t, db, p07Migration)
	if count(t, db, "SELECT COUNT(*) FROM app_directory WHERE registration_id=? AND mapping_mode='legacy' AND permission='none'", id[:]) != 1 {
		t.Fatal("closed registration history did not survive migration")
	}
}

func installP07BusinessSQL(t *testing.T, db *sql.DB, filename string) {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range strings.Split(string(data), ";") {
		if strings.TrimSpace(statement) != "" {
			sqlExec(t, db, statement)
		}
	}
}

func TestP07Baseline10UpgradeRollback(t *testing.T) {
	release := p06Release(t, "P07_BASELINE10_RELEASE")
	db, business := databaseAtBaseline(t, p06AliasMigration), databaseAtBaseline(t, "001_organization.sql")
	mirrorBusiness := databaseAtBaseline(t, "001_organization.sql")
	// The mysql client strips the terminator from single-statement trigger bodies.
	applyMigration(t, db, p06AliasMigration)
	applyMigration(t, db, p06DirectoryMigration)
	for _, file := range []string{"appinbox.sql", "appdirectory.sql", "pilot.sql"} {
		installP07BusinessSQL(t, business, filepath.Join(release, "schema", file))
		installP07BusinessSQL(t, mirrorBusiness, filepath.Join(release, "schema", file))
	}
	s := startTestServer(t, "p07-baseline10", db)
	s.settings.OIDC.PlatformClientID, s.settings.OIDC.PlatformAudience = "open-auth-platform", "open-auth-platform-api"
	s.rebuild(t)
	password := testSecret(24)
	if err := s.platform.Sessions.Initialize(t.Context(), 1, p06ReleaseAdmin, "", password); err != nil {
		t.Fatal(err)
	}
	oldOrigin, stopOld := startP06Gateway(t, s, db, release, p06ReleaseAdmin, password)
	restoreRoutes := p06SwitchGateway(t, s, oldOrigin)
	admin := newBrowser(t)
	loginBrowser(t, admin, s.origin, p06ReleaseAdmin, password, nil)
	f := createTestBase(t, s, admin, password, "P07 baseline 10 base")
	key := "p07-roll"
	var app, mirror operation.Result
	register := func(key, preset string, out *operation.Result) {
		t.Helper()
		requestJSON(t, admin, s.origin, "POST", "/v1/management/registrations", "", map[string]any{
			"base_id": f.owner.Base, "app_key": key, "name": key, "client_id": key, "audience": key + "-api",
			"redirect_uri": s.origin + "/callback/" + key, "ttl_seconds": 86400, "directory_preset": preset,
			"reason": "Build a baseline 10 registration using the original gateway",
		}, out, 200)
	}
	register(key, "production", &app)
	register("p07-roll-mirror", "administrative", &mirror)
	requestJSON(t, admin, s.origin, "POST", "/v1/management/registrations/"+mirror.ID.String()+"/directory", "", map[string]any{
		"preset": "administrative", "permission": "mirror", "root_ids": []uuid.UUID{f.owner.Base}, "local_accounts": "maintenance",
		"expected_version": "1", "reason": "Preserve the old mirror scope",
	}, nil, 200)

	cfg := directorypilot.Config{Issuer: s.origin, Preset: directorypilot.Production, Instance: "baseline10-pilot", Registration: app.ID,
		ClientID: key, ClientSecret: app.OIDCSecret, Credential: app.AppCredential, Maintainer: "p07-maintainer", MaintainerPassword: testSecret(24)}
	pilotOrigin, stopPilot := startP06OriginalPilot(t, release, business, cfg)
	cfg.Origin = pilotOrigin
	f.lifecycle(t, app.ID, "", "pause", "1", nil, 200)
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"redirect_uri": pilotOrigin + "/callback"}, 200)
	f.lifecycle(t, app.ID, "", "resume", "3", nil, 200)
	var before application.ConnectionStatus
	appCall(t, s, app.AppCredential, "GET", "/status", nil, &before, 200)
	waitP06Ack(t, db, app.ID, before.Committed)
	businessUser := p06PilotLogin(t, s, directoryPilot{origin: pilotOrigin}, f.login, f.password)
	var person struct{ ID string }
	requestJSON(t, businessUser, pilotOrigin, "GET", "/protected", "", nil, &person, 200)
	stopPilot()

	mirrorCfg := directorypilot.Config{Issuer: s.origin, Preset: directorypilot.Administrative, Instance: "baseline10-mirror", Registration: mirror.ID,
		ClientID: "p07-roll-mirror", ClientSecret: mirror.OIDCSecret, Credential: mirror.AppCredential,
		Maintainer: "p07-mirror-maintainer", MaintainerPassword: testSecret(24)}
	oldMirrorOrigin, stopOldMirror := startP06OriginalPilot(t, release, mirrorBusiness, mirrorCfg)
	retarget := func(reg uuid.UUID, version, origin string) operation.Result {
		t.Helper()
		paused := f.lifecycle(t, reg, "", "pause", version, nil, 200)
		configured := f.lifecycle(t, reg, "", "configure", paused.Version, map[string]any{"redirect_uri": origin + "/callback"}, 200)
		return f.lifecycle(t, reg, "", "resume", configured.Version, nil, 200)
	}
	oldMirror := retarget(mirror.ID, "2", oldMirrorOrigin)
	p08Await(t, func() bool {
		return count(t, db, "SELECT COUNT(*) FROM app_directory WHERE registration_id=? AND ready", mirror.ID[:]) == 1 &&
			count(t, mirrorBusiness, "SELECT COUNT(*) FROM open_auth_directory_person WHERE issuer=? AND subject=?", s.origin, f.owner.ID.String()) == 1
	}, "the original complete mirror did not load the member")
	mirrorUser := p06PilotLogin(t, s, directoryPilot{origin: oldMirrorOrigin}, f.login, f.password)
	var oldMirrorPerson struct{ ID string }
	requestJSON(t, mirrorUser, oldMirrorOrigin, "GET", "/protected", "", nil, &oldMirrorPerson, 200)
	requestJSON(t, mirrorUser, oldMirrorOrigin, "POST", "/activities", "", map[string]string{
		"organization_id": f.owner.Base.String(), "detail": "Before P07 complete mirror upgrade",
	}, nil, 201)
	stopOldMirror()
	stopOld()
	restoreRoutes()
	oldPlatform, oldBusiness := databaseAtBaseline(t, "001_organization.sql"), databaseAtBaseline(t, "001_organization.sql")
	copyP06Database(t, db, oldPlatform)
	copyP06Database(t, business, oldBusiness)

	applyMigration(t, db, p07Migration)
	for _, store := range []*sql.DB{business, mirrorBusiness} {
		installP07BusinessSQL(t, store, filepath.Join("..", "..", "..", "appdirectory", "upgrade-p07.sql"))
		installP07BusinessSQL(t, store, filepath.Join("..", "..", "directorypilot", "upgrade-p07.sql"))
	}
	if count(t, db, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 11 {
		t.Fatal("P07 migration did not reach baseline 11")
	}
	applyMigration(t, db, p08Migration)
	applyMigration(t, db, subjectAvatarMigration)
	applyMigration(t, db, autonomousSessionMigration)
	applyMigration(t, db, profileMigration)
	applyMigration(t, db, sharingMigration)
	applyMigration(t, db, "027_personnel.sql")
	applyMigration(t, db, "028_personnel_review.sql")
	installP07BusinessSQL(t, business, filepath.Join("..", "..", "..", "appdirectory", "upgrade-p08.sql"))
	installP07BusinessSQL(t, mirrorBusiness, filepath.Join("..", "..", "..", "appdirectory", "upgrade-p08.sql"))
	if me := p06Me(t, s, f.user); me.ID != f.owner.ID || me.TimeZone != "Etc/GMT-8" {
		t.Fatal("baseline upgrade changed the existing account or session")
	}
	var after application.ConnectionStatus
	appCall(t, s, app.AppCredential, "GET", "/status", nil, &after, 200)
	if before.Epoch != after.Epoch || after.Acked != before.Committed ||
		count(t, business, "SELECT COUNT(*) FROM pilot_person WHERE id=? AND subject=?", person.ID, f.owner.ID.String()) != 1 {
		t.Fatal("the upgrade lost business mapping, credentials or the safety event waterline")
	}
	var directory application.DirectoryAdminView
	requestJSON(t, admin, s.origin, "GET", "/v1/management/registrations/"+mirror.ID.String()+"/directory", "", nil, &directory, 200)
	if directory.MappingMode != appdirectory.CompleteMapping || directory.Permission != "mirror" || directory.Ready ||
		len(directory.Roots) != 1 || directory.Roots[0] != f.owner.Base {
		t.Fatalf("migration did not retain authority while invalidating the old projection: %+v", directory)
	}
	upgradedMirrorServer := httptest.NewUnstartedServer(nil)
	t.Cleanup(upgradedMirrorServer.Close)
	mirrorCfg.Origin = "http://" + upgradedMirrorServer.Listener.Addr().String()
	mirrorCfg.Instance = "upgraded-complete-mirror"
	upgradedMirror := retarget(mirror.ID, oldMirror.Version, mirrorCfg.Origin)
	pilot, err := directorypilot.New(t.Context(), mirrorBusiness, nil, mirrorCfg)
	if err != nil {
		t.Fatal(err)
	}
	upgradedMirrorServer.Config.Handler = pilot.Handler()
	upgradedMirrorServer.Start()
	if err := pilot.SyncSafety(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := pilot.SyncDirectory(t.Context()); err != nil {
		t.Fatal(err)
	}
	upgradedUser := p06PilotLogin(t, s, directoryPilot{origin: mirrorCfg.Origin}, f.login, f.password)
	var upgradedPerson struct{ ID string }
	requestJSON(t, upgradedUser, mirrorCfg.Origin, "GET", "/protected", "", nil, &upgradedPerson, 200)
	requestJSON(t, upgradedUser, mirrorCfg.Origin, "POST", "/activities", "", map[string]string{
		"organization_id": f.owner.Base.String(), "detail": "After P07 complete mirror upgrade",
	}, nil, 201)
	if oldMirrorPerson.ID == "" || upgradedPerson.ID != oldMirrorPerson.ID ||
		count(t, mirrorBusiness, "SELECT COUNT(*) FROM pilot_person WHERE id=? AND platform_person_id IS NOT NULL", oldMirrorPerson.ID) != 1 ||
		count(t, mirrorBusiness, "SELECT COUNT(*) FROM pilot_activity WHERE person_id=? AND organization_id=? AND detail='Before P07 complete mirror upgrade'",
			oldMirrorPerson.ID, f.owner.Base.String()) != 1 ||
		count(t, mirrorBusiness, `SELECT COUNT(*) FROM pilot_activity WHERE person_id=? AND organization_id=?
			AND detail='After P07 complete mirror upgrade' AND directory_relation_id IS NOT NULL`, oldMirrorPerson.ID, f.owner.Base.String()) != 1 {
		t.Fatal("rebuilding the complete mirror did not retain one personnel key for old and new activity")
	}
	f.freeze(t, true, 200)
	rotated := f.lifecycle(t, app.ID, "", "reissue_application", "4", nil, 200)
	f.lifecycle(t, mirror.ID, "", "close", upgradedMirror.Version, nil, 200)
	appCall(t, s, app.AppCredential, "GET", "/status", nil, nil, 401)
	appCall(t, s, mirror.AppCredential, "GET", "/status", nil, nil, 401)
	var latest application.ConnectionStatus
	appCall(t, s, rotated.AppCredential, "GET", "/status", nil, &latest, 200)

	sqlExec(t, oldPlatform, "UPDATE recovery_state SET generation=1,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1")
	oldOrigin, stopRestored := startP06Gateway(t, s, oldPlatform, release, p06ReleaseAdmin, password)
	defer stopRestored()
	p06SwitchGateway(t, s, oldOrigin)
	assertStatus(t, resourceRequest(t, newBrowser(t), s.origin, http.MethodGet, "/onboarding", "", "", "", "", nil), 200)
	requestJSON(t, f.user, s.origin, "GET", "/v1/management/me", "", nil, nil, 401)
	replay := f
	replay.s, replay.admin = &testServer{origin: s.origin, db: oldPlatform}, newBrowser(t)
	loginBrowser(t, replay.admin, s.origin, p06ReleaseAdmin, password, nil)
	replay.freeze(t, true, 200)
	fresh := replay.lifecycle(t, app.ID, "", "reissue_application", "4", nil, 200)
	replay.lifecycle(t, mirror.ID, "", "close", oldMirror.Version, nil, 200)
	cfg.Credential, cfg.Instance = fresh.AppCredential, "recovered-baseline10"
	restoredPilot, stopRestoredPilot := startP06OriginalPilot(t, release, oldBusiness, cfg)
	defer stopRestoredPilot()
	waitP06Ack(t, oldPlatform, app.ID, latest.Committed)
	requestJSON(t, businessUser, restoredPilot, "GET", "/protected", "", nil, nil, 403)
	appCall(t, s, app.AppCredential, "GET", "/status", nil, nil, 401)
	appCall(t, s, rotated.AppCredential, "GET", "/status", nil, nil, 401)
	appCall(t, s, mirror.AppCredential, "GET", "/status", nil, nil, 401)
	if count(t, oldBusiness, "SELECT COUNT(*) FROM pilot_person WHERE id=? AND subject=?", person.ID, f.owner.ID.String()) != 1 {
		t.Fatal("rollback lost the old business mapping")
	}
	t.Logf("A08/A13 real baseline 10 gateway, static build and pilot restored with the old mapping and safety ACK %d. Freeze, closure and credential rotation were replayed", latest.Committed)
}
