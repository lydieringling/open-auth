package credential

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/dbx"
)

func maskAddress(email string) *string {
	_, domain, ok := strings.Cut(email, "@")
	if !ok {
		return nil
	}
	return memberactivity.Text("***@" + domain)
}

// Supersession records the old action's outcome in the replacement transaction.
// Security invalidation instead leaves the audit-only outcome for the worker.
func supersedeLiveAction(ctx context.Context, tx *sql.Tx, target uuid.UUID, purpose string) error {
	var log memberactivity.Log
	var result string
	err := tx.QueryRowContext(ctx, `SELECT id,actor_id,acting_org_id,IF(expires_at<=UTC_TIMESTAMP(6),'expired','cancelled')
		FROM credential_action WHERE account_id=? AND purpose=? AND live_slot=1 AND member_outcome_pending FOR UPDATE`,
		target[:], purpose).Scan(&log.Operation, &log.Actor, &log.Org, &result)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE credential_action SET cancelled_at=UTC_TIMESTAMP(6) WHERE account_id=? AND purpose=? AND live_slot=1",
		target[:], purpose); err != nil {
		return err
	}
	if log.Operation == uuid.Nil {
		return nil
	}
	return recordMemberOutcome(ctx, tx, log, target, purpose, result)
}

// ReportMemberOutcome records expiry or security-driven cancellation. The
// cancellation remains audit-only, including old rows with no recorded cause.
func (p *Service) ReportMemberOutcome(ctx context.Context) (bool, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, target uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id,account_id FROM credential_action
		WHERE member_outcome_pending AND (cancelled_at IS NOT NULL OR expires_at<=UTC_TIMESTAMP(6))
		ORDER BY expires_at,id LIMIT 1`).Scan(&id, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Match the lock order used by issuance and security changes.
	if err := account.Lock(ctx, tx, target); err != nil {
		return false, err
	}
	var actor, org uuid.UUID
	var purpose string
	var cancelled bool
	err = tx.QueryRowContext(ctx, `SELECT actor_id,acting_org_id,purpose,cancelled_at IS NOT NULL FROM credential_action
		WHERE id=? AND member_outcome_pending AND (cancelled_at IS NOT NULL OR expires_at<=UTC_TIMESTAMP(6)) FOR UPDATE`,
		id[:]).Scan(&actor, &org, &purpose, &cancelled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	result := "expired"
	if cancelled {
		result = "cancelled"
	}
	log := memberactivity.Log{Operation: id, Actor: actor, Org: org, Silent: cancelled}
	if err := recordMemberOutcome(ctx, tx, log, target, purpose, result); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func recordMemberOutcome(ctx context.Context, tx *sql.Tx, log memberactivity.Log, target uuid.UUID, purpose, result string) error {
	if err := log.Record(ctx, tx, target, memberactivity.Change{Category: "credential", Action: "issue_" + purpose, Result: result}); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE credential_action SET member_outcome_pending=FALSE WHERE id=?", log.Operation[:])
	return err
}
