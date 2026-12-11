package account

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
)

const HireDateExempt = `(a.kind='cross_base' OR EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id)
	OR EXISTS(SELECT 1 FROM admin_duty d JOIN organization o ON o.id=d.org_id AND o.state='active'
		WHERE d.account_id=a.id AND d.live_slot=1))`

// SetHireDate runs under the account lock and changes only the date and account version.
func SetHireDate(ctx context.Context, tx *sql.Tx, id uuid.UUID, date *string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE account SET hire_date=?,version=version+1 WHERE id=?", date, id[:]); err != nil {
		return err
	}
	return preserveHireDateActions(ctx, tx, id)
}

// RestoreHireDate runs under the account lock after ending a management duty.
func RestoreHireDate(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*string, error) {
	res, err := tx.ExecContext(ctx, `UPDATE account a SET a.hire_date=DATE(TIMESTAMPADD(HOUR,8,a.created_at)),a.version=a.version+1
		WHERE a.id=? AND a.hire_date IS NULL AND NOT `+HireDateExempt, id[:])
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return nil, err
	}
	if err := preserveHireDateActions(ctx, tx, id); err != nil {
		return nil, err
	}
	var date string
	err = tx.QueryRowContext(ctx, "SELECT CAST(hire_date AS CHAR) FROM account WHERE id=?", id[:]).Scan(&date)
	return &date, err
}

// Carry forward only actions that matched the account before the date-only write.
// Consumption still validates the issuer, account authority and address.
func preserveHireDateActions(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	_, err := tx.ExecContext(ctx, `UPDATE credential_action c JOIN account a ON a.id=c.account_id
		JOIN engine_subject e ON e.account_id=a.id JOIN recovery_state g ON g.singleton=1
		SET c.expected_account_version=a.version
		WHERE c.account_id=? AND c.live_slot=1 AND c.expires_at>UTC_TIMESTAMP(6)
		AND ((a.state='pending' AND c.purpose='activate') OR (a.state<>'pending' AND c.purpose IN ('reset','change')))
		AND c.expected_account_version=a.version-1 AND c.expected_email_version=a.email_version
		AND c.expected_auth_epoch=a.auth_epoch AND c.expected_credential_epoch=e.credential_epoch
		AND c.recovery_generation=g.generation`, id[:])
	return err
}
