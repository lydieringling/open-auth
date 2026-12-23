-- Read only. Run against a stopped baseline 16 copy. No values or identifiers in output.
SELECT baseline_version FROM schema_baseline;
SELECT kind, home_base_id IS NULL AS missing_base, COUNT(*) accounts,
 SUM(employee_number IS NULL) missing_numbers,
 SUM(employee_number IS NOT NULL AND NOT REGEXP_LIKE(TRIM(employee_number),'^[a-zA-Z0-9._-]{1,64}$','c')) invalid_numbers,
 SUM(hire_date IS NULL) missing_dates,
 SUM(hire_date=DATE(TIMESTAMPADD(HOUR,8,created_at))) coincident_dates
 FROM account GROUP BY kind,missing_base;
SELECT COUNT(*) ambiguous_numbers FROM
 (SELECT 1 FROM account WHERE employee_number IS NOT NULL GROUP BY home_base_id,UPPER(TRIM(employee_number)) HAVING COUNT(*)>1) n;
SELECT COUNT(*) assignments, SUM(NOT e.enabled) disabled,
 SUM(x.valid_from<m.started_at OR x.valid_until<=x.valid_from OR
 (m.ended_at IS NOT NULL AND (x.valid_until IS NULL OR x.valid_until>m.ended_at))) outside_relation
 FROM position_assignment x JOIN position_entry e ON e.id=x.position_id JOIN membership m ON m.id=x.membership_id;
SELECT (SELECT COUNT(*) FROM app_registration) registrations,
 (SELECT COUNT(*) FROM member_feed) shared_cursors,
 (SELECT COUNT(*) FROM directory_outbox) retired_payloads,
 (SELECT COUNT(*) FROM app_directory_snapshot) retired_snapshots;
