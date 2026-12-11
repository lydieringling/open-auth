-- MySQL 8.4 / InnoDB. Stop the paired gateway and workers before applying baseline 12.
-- Guard each DDL statement so an interrupted upgrade can be resumed.
SET @p08_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='account' AND column_name='hire_date'), 'DO 0',
  'ALTER TABLE account ADD COLUMN hire_date DATE, ADD KEY account_hire_date (hire_date,id)');
PREPARE p08_stmt FROM @p08_ddl;
EXECUTE p08_stmt;
DEALLOCATE PREPARE p08_stmt;

SET @p08_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='app_directory' AND column_name='include_hire_date'), 'DO 0',
  'ALTER TABLE app_directory ADD COLUMN include_hire_date BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CHECK (NOT include_hire_date OR permission IN (''mirror'',''lookup''))');
PREPARE p08_stmt FROM @p08_ddl;
EXECUTE p08_stmt;
DEALLOCATE PREPARE p08_stmt;

CREATE TABLE IF NOT EXISTS member_activity (
  id BINARY(16) PRIMARY KEY,
  operation_id BINARY(16) NOT NULL,
  recipient_id BINARY(16) NOT NULL,
  actor_id BINARY(16),
  actor_name VARCHAR(160),
  acting_org_id BINARY(16),
  acting_org_name VARCHAR(160),
  approval_id BINARY(16),
  changes JSON NOT NULL CHECK (JSON_TYPE(changes)='ARRAY' AND JSON_LENGTH(changes)>0),
  occurred_at DATETIME(6) NOT NULL,
  retain_until DATETIME(6) NOT NULL,
  next_attempt_at DATETIME(6),
  delivered_at DATETIME(6),
  UNIQUE (operation_id,recipient_id),
  KEY member_activity_feed (recipient_id,occurred_at DESC,id),
  KEY member_activity_retention (retain_until),
  KEY member_activity_work (delivered_at,next_attempt_at,id),
  FOREIGN KEY (recipient_id) REFERENCES account(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

SET @p08_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='platform_message' AND column_name='member_activity_id'), 'DO 0',
  'ALTER TABLE platform_message MODIFY event_id BINARY(16), ADD COLUMN member_activity_id BINARY(16),
    ADD UNIQUE (member_activity_id,recipient_id), ADD FOREIGN KEY (member_activity_id) REFERENCES member_activity(id) ON DELETE CASCADE,
    ADD CHECK ((event_id IS NULL) <> (member_activity_id IS NULL))');
PREPARE p08_stmt FROM @p08_ddl;
EXECUTE p08_stmt;
DEALLOCATE PREPARE p08_stmt;

SET @p08_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='platform_notification_event' AND column_name='operation_id'), 'DO 0',
  'ALTER TABLE platform_notification_event ADD COLUMN operation_id BINARY(16)');
PREPARE p08_stmt FROM @p08_ddl;
EXECUTE p08_stmt;
DEALLOCATE PREPARE p08_stmt;

SET @p08_ddl = IF(EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
  AND table_name='credential_action' AND column_name='member_outcome_pending'), 'DO 0',
  'ALTER TABLE credential_action ADD COLUMN member_outcome_pending BOOLEAN NOT NULL DEFAULT FALSE,
    ADD KEY member_credential_outcome (member_outcome_pending,expires_at,id)');
PREPARE p08_stmt FROM @p08_ddl;
EXECUTE p08_stmt;
DEALLOCATE PREPARE p08_stmt;

START TRANSACTION;
UPDATE account a LEFT JOIN system_admin sa ON sa.account_id=a.id
  SET a.hire_date=DATE(TIMESTAMPADD(HOUR,8,a.created_at))
  WHERE a.kind='standard' AND sa.account_id IS NULL AND a.hire_date IS NULL
    AND (SELECT baseline_version FROM schema_baseline WHERE singleton=1)=11;

-- Only explicit subjects and verified approval-to-receipt links are recoverable.
-- Historical personal records contain summaries, without copying management reasons or risk details.
INSERT INTO member_activity (id,operation_id,recipient_id,actor_id,acting_org_id,approval_id,changes,occurred_at,retain_until)
  WITH historical AS (
    SELECT e.id,e.operation_id,e.subject_id,e.actor_id,e.acting_org_id,e.action,e.occurred_at,e.retain_until,
      r.id AS approval_id,r.subject_id AS approval_subject,r.initiator_id,
      CASE
        WHEN r.id IS NOT NULL THEN 'approval'
        WHEN e.action='change_account_status' THEN 'status'
        WHEN e.action IN ('change_membership','membership_history_correct','change_duty','membership_position','create_organization') THEN 'organization'
        WHEN e.action IN ('change_password','change_login_alias','verify_email','email_recovery','issue_activate','issue_change','issue_reset','redeem_activate','redeem_change','redeem_reset','set_email') THEN 'credential'
        ELSE 'identity'
      END AS category,
      IF(r.id IS NULL,'recorded',COALESCE(o.safe_result->>'$.state','recorded')) AS result_state
    FROM audit_entry e
    LEFT JOIN operation_receipt o ON o.operation_id=e.operation_id
      AND e.action IN ('register','withdraw_registration','invite_base','request_membership','decide_request')
    LEFT JOIN approval_request r ON r.id=UUID_TO_BIN(IF(IS_UUID(o.result_ref),o.result_ref,NULL))
    WHERE e.category='business_write' AND e.outcome='success' AND e.operation_id IS NOT NULL
      AND e.retain_until>UTC_TIMESTAMP(6) AND (SELECT baseline_version FROM schema_baseline WHERE singleton=1)=11
      AND (r.id IS NOT NULL OR e.action IN ('create_account','change_account_status',
        'profile_display_name','profile_phone','profile_time_zone','profile_avatar','cross_base_display_name','update_profile',
        'change_login_alias','set_email','verify_email','change_password','email_recovery',
        'issue_activate','issue_change','issue_reset','redeem_activate','redeem_change','redeem_reset',
        'change_membership','membership_history_correct','change_duty','membership_position','create_organization'))
  ), participants AS (
    SELECT historical.*,COALESCE(approval_subject,subject_id) AS recipient_id FROM historical
    UNION ALL SELECT historical.*,initiator_id FROM historical WHERE initiator_id IS NOT NULL
      AND NOT (initiator_id <=> COALESCE(approval_subject,subject_id))
  )
  SELECT CONCAT(RANDOM_BYTES(6),CHAR((ORD(RANDOM_BYTES(1)) & 15) | 64 USING binary),RANDOM_BYTES(1),
    CHAR((ORD(RANDOM_BYTES(1)) & 63) | 128 USING binary),RANDOM_BYTES(7)),operation_id,recipient_id,actor_id,acting_org_id,approval_id,
    JSON_ARRAY(JSON_OBJECT('category',category,'action',action,'result',result_state)),occurred_at,retain_until
  FROM participants WHERE recipient_id IS NOT NULL
  ON DUPLICATE KEY UPDATE member_activity.id=member_activity.id;

UPDATE schema_baseline SET baseline_version=12,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1 AND baseline_version=11;
COMMIT;
