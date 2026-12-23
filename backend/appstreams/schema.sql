-- MySQL 8.4, business DB. Owner is SHA-256(issuer, registration, stream).
CREATE TABLE IF NOT EXISTS open_auth_member_stream (
 owner CHAR(64) PRIMARY KEY, epoch CHAR(36) NOT NULL, authorization_version CHAR(36) NOT NULL,
 recovery_generation BIGINT UNSIGNED NOT NULL, directory_version BIGINT UNSIGNED NOT NULL,
 seq BIGINT UNSIGNED NOT NULL, fresh_at DATETIME(6), installed BOOLEAN NOT NULL
);
CREATE TABLE IF NOT EXISTS open_auth_member_stream_value (
 owner CHAR(64) NOT NULL, object_key VARCHAR(255) COLLATE utf8mb4_0900_bin NOT NULL,
 payload JSON NOT NULL, PRIMARY KEY(owner,object_key),
 FOREIGN KEY(owner) REFERENCES open_auth_member_stream(owner) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS open_auth_member_stream_review (
 owner CHAR(64) NOT NULL, epoch CHAR(36) NOT NULL, seq BIGINT UNSIGNED NOT NULL,
 object_key VARCHAR(255) COLLATE utf8mb4_0900_bin NOT NULL, affected JSON NOT NULL,
 PRIMARY KEY(owner,epoch,seq,object_key), FOREIGN KEY(owner) REFERENCES open_auth_member_stream(owner) ON DELETE CASCADE
);
