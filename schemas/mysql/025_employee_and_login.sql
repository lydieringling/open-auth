-- Baseline 15. Leave pre-upgrade login history unknown.

SET @profile_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='account' AND column_name='employee_number'), 'DO 0',
  'ALTER TABLE account ADD COLUMN employee_number VARCHAR(64) CHARACTER SET ascii COLLATE ascii_general_ci NULL, ADD UNIQUE KEY uq_account_employee_number(employee_number)');
PREPARE profile_stmt FROM @profile_ddl;
EXECUTE profile_stmt;
DEALLOCATE PREPARE profile_stmt;

SET @profile_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='app_registration' AND column_name='sync_employee_number'), 'DO 0',
  'ALTER TABLE app_registration ADD COLUMN sync_employee_number BOOLEAN NOT NULL DEFAULT FALSE');
PREPARE profile_stmt FROM @profile_ddl;
EXECUTE profile_stmt;
DEALLOCATE PREPARE profile_stmt;

SET @profile_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='account' AND column_name='last_login_at'), 'DO 0',
  'ALTER TABLE account ADD COLUMN last_login_at DATETIME(6) NULL');
PREPARE profile_stmt FROM @profile_ddl;
EXECUTE profile_stmt;
DEALLOCATE PREPARE profile_stmt;

SET @profile_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='sso_session' AND column_name='previous_login_at'), 'DO 0',
  'ALTER TABLE sso_session ADD COLUMN previous_login_at DATETIME(6) NULL');
PREPARE profile_stmt FROM @profile_ddl;
EXECUTE profile_stmt;
DEALLOCATE PREPARE profile_stmt;

UPDATE schema_baseline SET baseline_version=15,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=14;
