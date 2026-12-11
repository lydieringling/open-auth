-- Run once on the P-06 directory consumer schema before starting the paired P-07 build.
ALTER TABLE open_auth_directory_person ADD COLUMN person_id CHAR(36);
ALTER TABLE open_auth_directory_relation
  ADD COLUMN valid_from DATETIME(6),
  ADD COLUMN position_code VARCHAR(32),
  ADD COLUMN position_name VARCHAR(160),
  ADD COLUMN position_from DATETIME(6),
  ADD COLUMN position_version BIGINT UNSIGNED;
