package acceptance_test

import (
	"testing"

	"github.com/google/uuid"
)

const sharingMigration = "026_member_sharing.sql"

func TestP10SharingMigration(t *testing.T) {
	db := databaseAtBaseline(t, sharingMigration)
	base, id, epoch, event := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','Existing','active')", base[:])
	sqlExec(t, db, "INSERT INTO app_registration (id,app_key,name,base_id,state,ttl_seconds) VALUES (?,'previous','Previous',?,'paused',86400)", id[:], base[:])
	sqlExec(t, db, `INSERT INTO outbox_event(event_id,operation_id,registration_id,stream_epoch,seq,event_type,safe_payload,committed_at,next_attempt_at)
 VALUES(?,?,?,?,7,'display_name_changed',JSON_OBJECT('display_name','previous'),UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`, event[:], event[:], id[:], epoch[:])
	sqlExec(t, db, `INSERT INTO app_event(registration_id,stream_epoch,seq,event_id,event_type,public_payload,committed_at)
 SELECT registration_id,stream_epoch,seq,event_id,event_type,safe_payload,committed_at FROM outbox_event`)
	for range 2 {
		applyMigration(t, db, sharingMigration)
	}
	if count(t, db, "SELECT baseline_version FROM schema_baseline") != 16 || count(t, db, "SELECT COUNT(*) FROM member_feed") != 0 {
		t.Fatal("unexpected defaults")
	}
	if count(t, db, `SELECT COUNT(*) FROM outbox_event o JOIN app_event a USING(event_id,registration_id,stream_epoch,seq)
 WHERE seq=7 AND o.event_type='watermark' AND a.event_type='watermark' AND o.safe_payload=JSON_OBJECT('scope','registration') AND a.public_payload=o.safe_payload`) != 1 {
		t.Fatal("legacy name migration lost sequence or exposed data")
	}
}
