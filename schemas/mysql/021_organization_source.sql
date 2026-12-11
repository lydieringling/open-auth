-- MySQL 8.4 / InnoDB. Upgrade baseline 10 to 11 with paired gateway and consumers stopped.
CREATE TEMPORARY TABLE p07_mapping_preflight (unclassified BIGINT NOT NULL CHECK (unclassified=0));
INSERT INTO p07_mapping_preflight SELECT COUNT(*) FROM app_registration r LEFT JOIN app_directory d ON d.registration_id=r.id
  WHERE r.state<>'closed' AND (d.registration_id IS NULL OR d.preset='legacy');
DROP TEMPORARY TABLE p07_mapping_preflight;

ALTER TABLE account
  ADD COLUMN time_zone VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'Etc/GMT-8';

ALTER TABLE app_registration
  ADD COLUMN sync_time_zone BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE oidc_launch_context ADD COLUMN registration_version BIGINT UNSIGNED NOT NULL DEFAULT 0;

ALTER TABLE organization ADD COLUMN roster_open BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE membership ADD COLUMN position_version BIGINT UNSIGNED NOT NULL DEFAULT 1;

CREATE TABLE membership_revision (
  membership_id BINARY(16) NOT NULL,
  version BIGINT UNSIGNED NOT NULL,
  valid_from DATETIME(6) NOT NULL,
  valid_until DATETIME(6),
  recorded_at DATETIME(6) NOT NULL,
  actor_id BINARY(16),
  operation_id BINARY(16),
  source ENUM('baseline','account','administrative','approval','correction','backfill') NOT NULL,
  reason VARCHAR(1000) NOT NULL,
  PRIMARY KEY (membership_id,version),
  FOREIGN KEY (membership_id) REFERENCES membership(id),
  FOREIGN KEY (actor_id) REFERENCES account(id),
  CHECK (valid_until IS NULL OR valid_until>=valid_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

INSERT INTO membership_revision (membership_id,version,valid_from,valid_until,recorded_at,source,reason)
  SELECT id,1,started_at,ended_at,UTC_TIMESTAMP(6),'baseline','MySQL baseline 10' FROM membership;

CREATE TABLE position_entry (
  id BINARY(16) PRIMARY KEY,
  base_id BINARY(16) NOT NULL,
  code VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  name VARCHAR(160) NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  version BIGINT UNSIGNED NOT NULL DEFAULT 1,
  UNIQUE (base_id,code),
  FOREIGN KEY (base_id) REFERENCES organization(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE position_assignment (
  id BINARY(16) PRIMARY KEY,
  membership_id BINARY(16) NOT NULL,
  position_id BINARY(16) NOT NULL,
  assigned_name VARCHAR(160) NOT NULL,
  valid_from DATETIME(6) NOT NULL,
  valid_until DATETIME(6),
  recorded_at DATETIME(6) NOT NULL,
  actor_id BINARY(16) NOT NULL,
  operation_id BINARY(16) NOT NULL,
  source ENUM('administrative') NOT NULL DEFAULT 'administrative',
  reason VARCHAR(1000) NOT NULL,
  version BIGINT UNSIGNED NOT NULL DEFAULT 1,
  end_recorded_at DATETIME(6),
  end_actor_id BINARY(16),
  end_operation_id BINARY(16),
  end_source ENUM('administrative','approval'),
  end_reason VARCHAR(1000),
  live_slot TINYINT GENERATED ALWAYS AS (IF(valid_until IS NULL,1,NULL)) STORED,
  UNIQUE (membership_id,live_slot),
  KEY (position_id,live_slot,membership_id),
  FOREIGN KEY (membership_id) REFERENCES membership(id),
  FOREIGN KEY (position_id) REFERENCES position_entry(id),
  FOREIGN KEY (actor_id) REFERENCES account(id),
  FOREIGN KEY (end_actor_id) REFERENCES account(id),
  CHECK (valid_until IS NULL OR valid_until>=valid_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

ALTER TABLE app_directory
  DROP CHECK app_directory_chk_4,
  DROP CHECK app_directory_chk_6,
  CHANGE COLUMN preset mapping_mode ENUM('legacy','administrative','production','complete','partial') NOT NULL,
  ADD COLUMN include_positions BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN mapping_ready_version BIGINT UNSIGNED,
  ADD COLUMN mapping_ready_credential BIGINT UNSIGNED,
  ADD COLUMN mapping_ready_recovery BIGINT UNSIGNED;
UPDATE app_directory SET mapping_mode=CASE mapping_mode WHEN 'administrative' THEN 'complete' WHEN 'production' THEN 'partial' ELSE 'legacy' END;
ALTER TABLE app_directory
  MODIFY mapping_mode ENUM('legacy','complete','partial') NOT NULL,
  ADD CHECK (NOT include_positions OR permission IN ('mirror','lookup')),
  ADD CHECK (local_accounts<>'unmapped' OR mapping_mode='partial'),
  ADD CHECK (mapping_mode<>'legacy' OR (permission='none' AND local_accounts='disabled'));

-- Rebuild mirrors once to seed the newly projected identity and effective-time fields.
UPDATE app_directory SET scope_version=scope_version+1,epoch=UUID_TO_BIN(UUID()),ready=FALSE,source_ack=0,
  snapshot_watermark=NULL,ack_seq=0,delivered_seq=0,last_ack_at=NULL WHERE permission='mirror';
DELETE s FROM app_directory_snapshot s JOIN app_directory d ON d.registration_id=s.registration_id WHERE d.permission='mirror';

UPDATE schema_baseline SET baseline_version=11,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=10;
