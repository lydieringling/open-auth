-- Complete the P-11 G1 candidate upgrade with writers stopped.
DROP TEMPORARY TABLE IF EXISTS p11_review_guard;
CREATE TEMPORARY TABLE p11_review_guard (v INT CHECK(v IN (17,18)));
INSERT INTO p11_review_guard SELECT baseline_version FROM schema_baseline WHERE singleton=1;

CREATE TABLE IF NOT EXISTS personnel_grant_transition (
 grant_id BINARY(16) NOT NULL, version BIGINT UNSIGNED NOT NULL,
 operation_id BINARY(16) NOT NULL, reason VARCHAR(1000) NOT NULL,
 PRIMARY KEY(grant_id,version), FOREIGN KEY(grant_id) REFERENCES personnel_grant(id)
);
CREATE TABLE IF NOT EXISTS personnel_sharing_draft (
 id BINARY(16) PRIMARY KEY, registration_id BINARY(16) NOT NULL, body JSON NOT NULL,
 expires_at DATETIME(6) NOT NULL, KEY(expires_at),
 FOREIGN KEY(registration_id) REFERENCES app_registration(id) ON DELETE CASCADE
);

UPDATE schema_baseline SET baseline_version=18,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=17;
DROP TEMPORARY TABLE p11_review_guard;
