-- Run once in each P-06 pilot database after upgrading appdirectory.
ALTER TABLE pilot_config
  MODIFY preset ENUM('administrative','production') DEFAULT NULL,
  ADD COLUMN writes_paused BOOLEAN NOT NULL DEFAULT FALSE,
  ADD COLUMN reviewed_version BIGINT UNSIGNED;
ALTER TABLE pilot_person ADD COLUMN platform_person_id CHAR(36) UNIQUE;
ALTER TABLE pilot_activity
  ADD COLUMN directory_relation_id CHAR(36),
  ADD COLUMN directory_valid_from DATETIME(6),
  ADD COLUMN directory_position_code VARCHAR(32),
  ADD COLUMN directory_position_version BIGINT UNSIGNED;
