-- Baseline 13. Existing registrations retain their grants and start without avatar access.
SET @avatar_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='app_registration' AND column_name='sync_avatar'), 'DO 0',
  'ALTER TABLE app_registration ADD COLUMN sync_avatar BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT registration_sync_avatar CHECK (sync_avatar IN (0,1))');
PREPARE avatar_stmt FROM @avatar_ddl;
EXECUTE avatar_stmt;
DEALLOCATE PREPARE avatar_stmt;

UPDATE schema_baseline SET baseline_version=13,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=12;
