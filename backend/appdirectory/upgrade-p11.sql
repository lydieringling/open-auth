-- Quiesce directory consumers. Keep appinbox and business identities.
SET @person_legacy=(SELECT EXISTS(SELECT 1 FROM information_schema.columns
 WHERE table_schema=DATABASE() AND table_name='open_auth_directory_person' AND column_name='hire_date'));
SET @person_name_required=(SELECT EXISTS(SELECT 1 FROM information_schema.columns
 WHERE table_schema=DATABASE() AND table_name='open_auth_directory_person' AND column_name='display_name' AND is_nullable='NO'));
SET @relation_drops=(SELECT GROUP_CONCAT(CONCAT('DROP COLUMN ',column_name) ORDER BY ordinal_position)
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='open_auth_directory_relation'
 AND column_name IN ('position_code','position_name','position_from','position_version'));
SET @upgrade=(@person_legacy OR @person_name_required OR @relation_drops IS NOT NULL);

START TRANSACTION;
DELETE FROM open_auth_directory_snapshot_stage WHERE @upgrade;
DELETE FROM open_auth_directory_inbox WHERE @upgrade;
DELETE FROM open_auth_directory_relation WHERE @upgrade;
DELETE FROM open_auth_directory_person WHERE @upgrade;
DELETE FROM open_auth_directory_org WHERE @upgrade;
DELETE FROM open_auth_directory_state WHERE @upgrade;
COMMIT;

SET @ddl=IF(@person_legacy,'ALTER TABLE open_auth_directory_person DROP COLUMN hire_date, MODIFY display_name VARCHAR(160) NULL',
 IF(@person_name_required,'ALTER TABLE open_auth_directory_person MODIFY display_name VARCHAR(160) NULL','DO 0'));
PREPARE upgrade_stmt FROM @ddl;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;

SET @ddl=IF(@relation_drops IS NULL,'DO 0',CONCAT('ALTER TABLE open_auth_directory_relation ',@relation_drops));
PREPARE upgrade_stmt FROM @ddl;
EXECUTE upgrade_stmt;
DEALLOCATE PREPARE upgrade_stmt;
