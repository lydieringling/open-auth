-- A baseline start waits for in-flight writers, including writers that saw no subscriber.
CREATE TABLE IF NOT EXISTS member_feed_barrier (
 singleton TINYINT PRIMARY KEY CHECK(singleton=1)
) ENGINE=InnoDB;
INSERT IGNORE INTO member_feed_barrier VALUES (1);

CREATE TABLE IF NOT EXISTS member_feed (
 registration_id BINARY(16) PRIMARY KEY,
 policy JSON NOT NULL,
 epoch BINARY(16) NOT NULL,
 recovery_generation BIGINT UNSIGNED NOT NULL DEFAULT 0,
 high_seq BIGINT UNSIGNED NOT NULL DEFAULT 0,
 delivered_seq BIGINT UNSIGNED NOT NULL DEFAULT 0,
 ack_seq BIGINT UNSIGNED NOT NULL DEFAULT 0,
 CHECK(ack_seq<=delivered_seq AND delivered_seq<=high_seq),
 FOREIGN KEY(registration_id) REFERENCES app_registration(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS member_feed_event (
 registration_id BINARY(16) NOT NULL,
 seq BIGINT UNSIGNED NOT NULL,
 payload JSON NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(registration_id,seq),
 FOREIGN KEY(registration_id) REFERENCES member_feed(registration_id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Preserve contiguous safety sequences without retaining superseded profile values.
UPDATE outbox_event SET event_type='watermark',safe_payload=JSON_OBJECT('scope','registration')
 WHERE event_type='display_name_changed';
UPDATE app_event SET event_type='watermark',public_payload=JSON_OBJECT('scope','registration')
 WHERE event_type='display_name_changed';

UPDATE schema_baseline SET baseline_version=16,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=15;
