-- Baseline 14. Existing registrations keep managed sessions.
SET @session_policy_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='app_registration' AND column_name='session_policy'), 'DO 0',
  'ALTER TABLE app_registration ADD COLUMN session_policy ENUM(''managed'',''autonomous'') NOT NULL DEFAULT ''managed'',
    ADD CONSTRAINT registration_autonomous_ttl CHECK (session_policy<>''autonomous'' OR ttl_seconds<=2592000)');
PREPARE session_policy_stmt FROM @session_policy_ddl;
EXECUTE session_policy_stmt;
DEALLOCATE PREPARE session_policy_stmt;

SET @local_accounts_ddl = IF(EXISTS(SELECT 1 FROM information_schema.table_constraints WHERE constraint_schema=DATABASE()
  AND table_name='app_directory' AND constraint_name='directory_all_local_accounts'), 'DO 0',
  'ALTER TABLE app_directory MODIFY COLUMN local_accounts ENUM(''disabled'',''maintenance'',''unmapped'',''all'') NOT NULL,
    ADD CONSTRAINT directory_all_local_accounts CHECK (local_accounts<>''all'' OR (mapping_mode=''partial'' AND permission=''none''))');
PREPARE local_accounts_stmt FROM @local_accounts_ddl;
EXECUTE local_accounts_stmt;
DEALLOCATE PREPARE local_accounts_stmt;

UPDATE schema_baseline SET baseline_version=14,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=13;
