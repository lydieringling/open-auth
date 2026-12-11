-- Apply to the P-07 business directory before starting the P-08 consumer.
SET @p08_directory_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='open_auth_directory_person' AND column_name='hire_date'), 'DO 0',
  'ALTER TABLE open_auth_directory_person ADD COLUMN hire_date DATE');
PREPARE p08_directory_stmt FROM @p08_directory_ddl;
EXECUTE p08_directory_stmt;
DEALLOCATE PREPARE p08_directory_stmt;
