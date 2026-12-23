-- Stop writers. MySQL 8.4 DDL is atomic per statement, so guard each retirement independently.
DROP TEMPORARY TABLE IF EXISTS p11_guard;
CREATE TEMPORARY TABLE p11_guard (v INT CHECK(v IN (16,17)));
INSERT INTO p11_guard SELECT baseline_version FROM schema_baseline WHERE singleton=1;
SET @upgrade=(SELECT v=16 FROM p11_guard);
CREATE TABLE IF NOT EXISTS personnel_candidate (
 id BINARY(16) PRIMARY KEY, person_id BINARY(16) NOT NULL, source_kind VARCHAR(20) NOT NULL,
 source_id BINARY(16) NOT NULL, source_version BIGINT UNSIGNED NOT NULL, batch VARCHAR(32) DEFAULT 'baseline16',
 evidence JSON NOT NULL, state ENUM('pending','conflict','adopted','excluded') NOT NULL,
 request_id BINARY(16), reviewer BINARY(16), result_version BIGINT UNSIGNED,
 UNIQUE(source_kind,source_id,source_version), KEY(person_id,state)
);
CREATE TABLE IF NOT EXISTS personnel_root (
 person_id BINARY(16) PRIMARY KEY, base_id BINARY(16) NOT NULL, version BIGINT UNSIGNED NOT NULL,
 facts JSON NOT NULL, next_boundary DATETIME(6), KEY(base_id), KEY(next_boundary),
 FOREIGN KEY(person_id) REFERENCES account(id), FOREIGN KEY(base_id) REFERENCES organization(id)
);
CREATE TABLE IF NOT EXISTS personnel_revision (
 person_id BINARY(16) NOT NULL, version BIGINT UNSIGNED NOT NULL, facts JSON NOT NULL,
 request_id BINARY(16), operation_id BINARY(16) NOT NULL, recorded_at DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(person_id,version), UNIQUE(person_id,operation_id), FOREIGN KEY(person_id) REFERENCES personnel_root(person_id)
);
CREATE TABLE IF NOT EXISTS personnel_position (
 membership_id BINARY(16) NOT NULL, valid_from DATETIME(6) NOT NULL, valid_until DATETIME(6),
 person_id BINARY(16) NOT NULL, name VARCHAR(160) NOT NULL,
 PRIMARY KEY(membership_id,valid_from), KEY(person_id), FOREIGN KEY(membership_id) REFERENCES membership(id)
);
CREATE TABLE IF NOT EXISTS personnel_grant (
 id BINARY(16) PRIMARY KEY, base_id BINARY(16) NOT NULL, account_id BINARY(16) NOT NULL,
 issuer BINARY(16) NOT NULL, authority BINARY(16) NOT NULL, role ENUM('lead','editor','reviewer') NOT NULL,
 scope JSON NOT NULL, valid_from DATETIME(6) NOT NULL, valid_until DATETIME(6),
 state ENUM('active','paused','revoked','expired') DEFAULT 'active', version BIGINT UNSIGNED DEFAULT 1,
 reason VARCHAR(1000) NOT NULL, KEY(account_id,state), KEY(base_id,state), KEY(authority),
 FOREIGN KEY(account_id) REFERENCES account(id)
);
CREATE TABLE IF NOT EXISTS personnel_request (
 id BINARY(16) PRIMARY KEY, base_id BINARY(16) NOT NULL, person_id BINARY(16) NOT NULL,
 applicant BINARY(16) NOT NULL, reviewer BINARY(16), review_grant BINARY(16),
 proposal JSON NOT NULL, decision JSON, state ENUM('pending','scheduled','effective','withdrawn','rejected','invalid','expired','cancelled','conflict') NOT NULL,
 version BIGINT UNSIGNED DEFAULT 1, effective_at DATETIME(6) NOT NULL, expires_at DATETIME(6) NOT NULL,
 submitted_at DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6), decided_at DATETIME(6), applied_at DATETIME(6), file_retry_at DATETIME(6),
 result_version BIGINT UNSIGNED, KEY(state,effective_at,id), KEY(base_id,state), KEY(person_id,state),
 FOREIGN KEY(person_id) REFERENCES account(id)
);
CREATE TABLE IF NOT EXISTS personnel_task (
 request_id BINARY(16) NOT NULL, recipient_id BINARY(16) NOT NULL, activity_id BINARY(16),
 PRIMARY KEY(request_id,recipient_id), KEY(recipient_id), FOREIGN KEY(request_id) REFERENCES personnel_request(id)
);
CREATE TABLE IF NOT EXISTS personnel_file (
 id BINARY(16) PRIMARY KEY, person_id BINARY(16) NOT NULL, uploader BINARY(16) NOT NULL,
 request_id BINARY(16) NOT NULL, category ENUM('sample','contract','basis','decision') NOT NULL,
 object_id BINARY(16), name VARCHAR(255) NOT NULL, content_type VARCHAR(120) NOT NULL,
 size_bytes INT UNSIGNED NOT NULL, digest CHAR(64) NOT NULL, created_at DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6),
 bound BOOLEAN DEFAULT FALSE, revision BIGINT UNSIGNED, KEY(request_id), KEY(person_id,revision)
);
CREATE TABLE IF NOT EXISTS personnel_confirmation (
 id BINARY(16) PRIMARY KEY, registration_id BINARY(16) NOT NULL, grant_id BINARY(16) NOT NULL,
 policy JSON NOT NULL, consumed BOOLEAN DEFAULT FALSE, created_at DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6)
);
CREATE TABLE IF NOT EXISTS stream_policy (
 registration_id BINARY(16) NOT NULL, stream VARCHAR(24) NOT NULL, policy JSON NOT NULL,
 authorization BINARY(16) NOT NULL, PRIMARY KEY(registration_id,stream),
 FOREIGN KEY(registration_id) REFERENCES app_registration(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS stream_progress (
 registration_id BINARY(16) NOT NULL, stream VARCHAR(24) NOT NULL,
 epoch BINARY(16) NOT NULL, recovery_generation BIGINT UNSIGNED DEFAULT 0,
 high_seq BIGINT UNSIGNED DEFAULT 0, delivered_seq BIGINT UNSIGNED DEFAULT 0, ack_seq BIGINT UNSIGNED DEFAULT 0,
 start_key VARCHAR(128), previous_epoch BINARY(16),
 PRIMARY KEY(registration_id,stream), CHECK(ack_seq<=delivered_seq AND delivered_seq<=high_seq),
 FOREIGN KEY(registration_id,stream) REFERENCES stream_policy(registration_id,stream) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS stream_event (
 registration_id BINARY(16) NOT NULL, stream VARCHAR(24) NOT NULL, epoch BINARY(16) NOT NULL,
 seq BIGINT UNSIGNED NOT NULL, payload JSON NOT NULL, created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(registration_id,stream,epoch,seq), FOREIGN KEY(registration_id,stream) REFERENCES stream_progress(registration_id,stream) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS personnel_replica (
 registration_id BINARY(16) NOT NULL, stream VARCHAR(24) NOT NULL DEFAULT 'personnel',
 person_id BINARY(16) NOT NULL, visible_hash CHAR(64) NOT NULL, sent BOOLEAN DEFAULT FALSE,
 PRIMARY KEY(registration_id,stream,person_id), FOREIGN KEY(registration_id,stream) REFERENCES stream_progress(registration_id,stream) ON DELETE CASCADE
);

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='account' AND column_name='employee_number'),'INSERT INTO personnel_candidate(id,person_id,source_kind,source_id,source_version,evidence,state)
 SELECT UUID_TO_BIN(UUID()),id,''staff'',id,version,JSON_OBJECT(''value'',employee_number,''created_at'',created_at,''origin'',''unknown''),
 IF(home_base_id IS NULL OR kind<>''standard'' OR EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=account.id) OR NOT REGEXP_LIKE(TRIM(employee_number),''^[a-zA-Z0-9._-]{1,64}$'',''c''),''conflict'',''pending'')
 FROM account WHERE employee_number IS NOT NULL ON DUPLICATE KEY UPDATE batch=batch','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='account' AND column_name='hire_date'),'INSERT INTO personnel_candidate(id,person_id,source_kind,source_id,source_version,evidence,state)
 SELECT UUID_TO_BIN(UUID()),id,''employment'',id,version,JSON_OBJECT(''value'',hire_date,''created_at'',created_at,''origin'',''unknown''),
 IF(home_base_id IS NULL OR kind<>''standard'' OR EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=account.id) ,''conflict'',''pending'')
 FROM account WHERE hire_date IS NOT NULL ON DUPLICATE KEY UPDATE batch=batch','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='position_assignment' AND column_name='id'),'INSERT INTO personnel_candidate(id,person_id,source_kind,source_id,source_version,evidence,state)
 SELECT UUID_TO_BIN(UUID()),m.account_id,''position'',x.id,x.version,
 JSON_OBJECT(''membership_id'',BIN_TO_UUID(m.id),''position_id'',BIN_TO_UUID(x.position_id),''assigned_name'',x.assigned_name,''from'',x.valid_from,''until'',x.valid_until,''dictionary_version'',NULL,''operation_id'',BIN_TO_UUID(x.operation_id),''reason'',x.reason),''conflict''
 FROM position_assignment x JOIN membership m ON m.id=x.membership_id ON DUPLICATE KEY UPDATE batch=batch','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

-- Keep the three surviving display read permissions. No subscription,
-- directory name or personnel authority is inferred from old permissions.
INSERT INTO stream_policy(registration_id,stream,policy,authorization)
 SELECT id,'platform_profile',JSON_OBJECT('read',JSON_MERGE_PRESERVE(
 IF(sync_display_name,JSON_ARRAY('display_name'),JSON_ARRAY()),
 IF(sync_avatar,JSON_ARRAY('avatar'),JSON_ARRAY()),
 IF(sync_time_zone,JSON_ARRAY('time_zone'),JSON_ARRAY())),'subscribe',JSON_ARRAY()),UUID_TO_BIN(UUID())
 FROM app_registration a WHERE @upgrade AND (sync_display_name OR sync_avatar OR sync_time_zone)
 AND NOT EXISTS(SELECT 1 FROM stream_policy p WHERE p.registration_id=a.id AND p.stream='platform_profile');
INSERT INTO stream_progress(registration_id,stream,epoch)
 SELECT p.registration_id,p.stream,UNHEX(REPEAT('00',16)) FROM stream_policy p WHERE @upgrade
 AND NOT EXISTS(SELECT 1 FROM stream_progress f WHERE f.registration_id=p.registration_id AND f.stream=p.stream);

DROP TABLE IF EXISTS member_feed_event,member_feed,position_assignment;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='account' AND column_name='employee_number'),'ALTER TABLE account DROP COLUMN employee_number','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='account' AND column_name='hire_date'),'ALTER TABLE account DROP COLUMN hire_date','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='membership' AND column_name='position_version'),'ALTER TABLE membership DROP COLUMN position_version','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='app_registration' AND column_name='sync_employee_number'),'ALTER TABLE app_registration DROP COLUMN sync_employee_number','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='app_directory' AND column_name='include_positions'),'ALTER TABLE app_directory DROP CHECK app_directory_chk_6, DROP COLUMN include_positions','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='app_directory' AND column_name='include_hire_date'),'ALTER TABLE app_directory DROP CHECK app_directory_chk_9, DROP COLUMN include_hire_date','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @p11=IF(@upgrade AND NOT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='app_directory' AND column_name='include_display_name'),'ALTER TABLE app_directory ADD COLUMN include_display_name BOOLEAN NOT NULL DEFAULT FALSE','DO 0');
PREPARE upgrade_stmt FROM @p11;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

-- Make the directory invalidation and baseline marker one durable change.
START TRANSACTION;
DELETE FROM app_directory_snapshot WHERE @upgrade;
DELETE FROM directory_outbox WHERE @upgrade;
UPDATE directory_clock SET pruned_through=high_seq WHERE @upgrade;
UPDATE app_directory SET scope_version=scope_version+1,epoch=UUID_TO_BIN(UUID()),ready=FALSE,
 source_ack=0,ack_seq=0,delivered_seq=0,last_ack_at=NULL,snapshot_watermark=NULL,mapping_ready_version=NULL
 WHERE @upgrade AND permission='mirror';
UPDATE schema_baseline SET baseline_version=17,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=16;
COMMIT;
DROP TEMPORARY TABLE p11_guard;
