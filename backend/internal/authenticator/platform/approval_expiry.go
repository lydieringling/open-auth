package platform

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/dbx"
)

// ExpireApproval records one natural expiry and its recipient-visible results.
func (p *Service) ExpireApproval(ctx context.Context) (bool, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, subject, initiator uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id,subject_id,initiator_id FROM approval_request
		WHERE state='pending' AND expires_at<=UTC_TIMESTAMP(6) ORDER BY expires_at,id LIMIT 1`).Scan(&id, &subject, &initiator)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Explicit decisions lock participants before the request. Keep the same
	// order when expiry writes the participants' audit records.
	if err := account.LockAll(ctx, tx, subject, initiator); err != nil {
		return false, err
	}
	r, err := loadApproval(ctx, tx, id, true)
	if err != nil {
		return false, err
	}
	if r.state != "pending" || !r.expired {
		return true, nil
	}
	if err := resolveApproval(ctx, tx, r, "expired"); err != nil {
		return false, err
	}
	op := uuid.New()
	if r.kind != "register" {
		if err := enqueueNotification(ctx, tx, r.id, op, r.version+1, "result", "", "expired"); err != nil {
			return false, err
		}
		activity := memberactivity.Log{Operation: op, Approval: r.id, Silent: true}
		change := memberactivity.Change{Category: "approval", Action: "approval_expired", Result: "expired", Label: r.kind}
		if err := recordApproval(ctx, tx, activity, r.subject, r.initiator, change); err != nil {
			return false, err
		}
	}
	if err := operation.Audit(ctx, tx, uuid.Nil, r.target, r.subject, uuid.Nil, op, "approval_expired"); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
