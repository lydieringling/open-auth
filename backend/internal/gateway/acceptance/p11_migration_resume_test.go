//go:build p11_migrations

package acceptance_test

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func migrationStatements(t *testing.T, path string) []string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return strings.Split(strings.TrimSuffix(strings.TrimSpace(string(b)), ";"), ";")
}

func interruptMigration(t *testing.T, db *sql.DB, parts []string, n int) {
	t.Helper()
	c, e := db.Conn(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	for i, q := range parts[:n] {
		if _, e := c.ExecContext(t.Context(), q); e != nil {
			t.Fatalf("at %d %v", i+1, e)
		}
	}
	// Drop session variables and temporary objects before resuming on a fresh connection.
	if err := c.Raw(func(any) error { return driver.ErrBadConn }); err != driver.ErrBadConn {
		t.Fatal(err)
	}
}

func TestG1PersonnelMigration(t *testing.T) {
	const file = "027_personnel.sql"
	parts := migrationStatements(t, "../../../../schemas/mysql/"+file)
	for n := 0; n <= len(parts); n++ {
		t.Run(fmt.Sprintf("%02d", n), func(t *testing.T) {
			db := databaseAtBaseline(t, file)
			base, id, rel, pos, app := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
			sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','Synthetic','active')", base[:])
			sqlExec(t, db, "INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at,hire_date,employee_number,version) VALUES(?,?,'demo','Fixture','pending',UTC_TIMESTAMP(6),'2011-01-01','00ab',4)", id[:], base[:])
			sqlExec(t, db, "INSERT INTO membership(id,account_id,org_id,started_at) VALUES(?,?,?,'2011-01-01')", rel[:], id[:], base[:])
			sqlExec(t, db, "INSERT INTO position_entry(id,base_id,code,name,enabled,version) VALUES(?,?,'op','new',0,6)", pos[:], base[:])
			sqlExec(t, db, "INSERT INTO position_assignment(id,membership_id,position_id,assigned_name,valid_from,recorded_at,actor_id,operation_id,reason,version) VALUES(UUID_TO_BIN(UUID()),?,?,'old','2011-01-01',UTC_TIMESTAMP(6),?,UUID_TO_BIN(UUID()),'synthetic',3)", rel[:], pos[:], id[:])
			sqlExec(t, db, "INSERT INTO app_registration(id,app_key,name,base_id,state,ttl_seconds,sync_display_name,sync_employee_number) VALUES (?,'test','test',?,'paused',86400,1,1)", app[:], base[:])
			sqlExec(t, db, "INSERT INTO app_directory(registration_id,mapping_mode,permission,root_ids,local_accounts,epoch,ready) VALUES (?,'complete','mirror',JSON_ARRAY(BIN_TO_UUID(?)),'maintenance',UUID_TO_BIN(UUID()),1)", app[:], base[:])
			interruptMigration(t, db, parts, n)
			applyMigration(t, db, file)
			sqlExec(t, db, "UPDATE personnel_candidate SET state='excluded' WHERE source_kind='staff'")
			v := count(t, db, "SELECT scope_version FROM app_directory")
			applyMigration(t, db, file)
			if v != 2 || count(t, db, "SELECT scope_version FROM app_directory") != 2 {
				t.Fatalf("mirror scope advanced more than once at cut %d", n)
			}
			t.Logf("cut=%d baseline=%d mirrorScope=%d afterSecond=%d", n, count(t, db, "SELECT baseline_version FROM schema_baseline"), v, count(t, db, "SELECT scope_version FROM app_directory"))
			for _, q := range []string{
				"SELECT COUNT(*) FROM schema_baseline WHERE baseline_version=17",
				"SELECT COUNT(*) FROM account WHERE version=4 AND id=(SELECT account_id FROM membership WHERE live_slot=1)",
				"SELECT COUNT(*) FROM personnel_candidate WHERE source_kind='staff' AND state='excluded' AND evidence->>'$.value'='00ab'",
				"SELECT COUNT(*) FROM personnel_candidate WHERE source_kind='employment' AND state='pending' AND evidence->>'$.value'='2011-01-01'",
				"SELECT COUNT(*) FROM personnel_candidate WHERE source_kind='position' AND state='conflict' AND source_version=3 AND evidence->>'$.assigned_name'='old' AND JSON_TYPE(evidence->'$.dictionary_version')='NULL'",
				"SELECT (SELECT COUNT(*) FROM personnel_candidate)=3 AND NOT EXISTS(SELECT 1 FROM personnel_root)",
				"SELECT COUNT(*) FROM app_directory WHERE NOT ready AND NOT include_display_name",
				"SELECT COUNT(*) FROM stream_policy WHERE stream='platform_profile' AND JSON_LENGTH(policy->'$.subscribe')=0 AND policy->>'$.read[0]'='display_name' AND JSON_LENGTH(policy->'$.read')=1",
				"SELECT (SELECT COUNT(*) FROM stream_policy)=1 AND (SELECT COUNT(*) FROM stream_progress)=1",
				"SELECT NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND (table_name IN ('position_assignment','member_feed','member_feed_event') OR column_name IN ('hire_date','employee_number','position_version','include_positions','include_hire_date','sync_employee_number')))",
			} {
				if count(t, db, q) != 1 {
					t.Fatal(q)
				}
			}
		})
	}
}

func TestG1ReviewUpgrade(t *testing.T) {
	const file = "028_personnel_review.sql"
	parts := migrationStatements(t, "../../../../schemas/mysql/"+file)
	for n := 0; n <= len(parts); n++ {
		t.Run(fmt.Sprintf("%02d", n), func(t *testing.T) {
			db := databaseAtBaseline(t, file)
			interruptMigration(t, db, parts, n)
			applyMigration(t, db, file)
			applyMigration(t, db, file)
			if count(t, db, "SELECT baseline_version FROM schema_baseline") != 18 || count(t, db, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name IN ('personnel_grant_transition','personnel_sharing_draft')") != 2 {
				t.Fatal("target schema missing")
			}
		})
	}
}

func TestG1BusinessUpgrade(t *testing.T) {
	old := p06Release(t, "P11_BASELINE16_RELEASE")
	parts := migrationStatements(t, "../../../appdirectory/upgrade-p11.sql")
	for n := 0; n <= len(parts); n++ {
		t.Run(fmt.Sprintf("%02d", n), func(t *testing.T) {
			db := databaseAtBaseline(t, "001_organization.sql")
			installP07BusinessSQL(t, db, filepath.Join(old, "backend", "appdirectory", "schema.sql"))
			sqlExec(t, db, "INSERT INTO open_auth_directory_person(registration_id,issuer,subject,person_id,display_name,state,frozen,hire_date) VALUES(UUID(),'test',UUID(),UUID(),'Old','active',0,'2020-01-01')")
			interruptMigration(t, db, parts, n)
			installP07BusinessSQL(t, db, "../../../appdirectory/upgrade-p11.sql")
			if count(t, db, "SELECT COUNT(*) FROM open_auth_directory_person") != 0 {
				t.Fatal("old projection survived")
			}
			if count(t, db, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND (table_name='open_auth_directory_relation' AND column_name LIKE 'position%' OR table_name='open_auth_directory_person' AND column_name='hire_date')") != 0 {
				t.Fatal("old fields survived")
			}
			sqlExec(t, db, "INSERT INTO open_auth_directory_person(registration_id,issuer,subject,person_id,display_name,state,frozen) VALUES(UUID(),'test',UUID(),UUID(),NULL,'active',0)")
			installP07BusinessSQL(t, db, "../../../appdirectory/upgrade-p11.sql")
			if count(t, db, "SELECT COUNT(*) FROM open_auth_directory_person WHERE display_name IS NULL") != 1 {
				t.Fatal("re-run removed the rebuilt projection")
			}
			t.Logf("cut=%d resume OK, rebuilt projection preserved", n)
		})
	}
}
