package account

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/entitlement"
	"open-auth/internal/engine"
)

// Authority reads account and registration rows for both in-process modules.
const (
	Standard  = "standard"
	CrossBase = "cross_base"
)

type Authority struct{ DB *sql.DB }

// RecordLogin runs under LockAccount only when a new SSO session is created.
func (Authority) RecordLogin(ctx context.Context, tx *sql.Tx, id, sid uuid.UUID, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE sso_session SET previous_login_at=(SELECT last_login_at FROM account WHERE id=?)
 WHERE sid=? AND account_id=?`, id[:], sid[:], id[:]); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE account SET last_login_at=? WHERE id=?", at, id[:])
	return err
}

func (a Authority) FindLogin(ctx context.Context, name string) (uuid.UUID, error) {
	var id uuid.UUID
	if strings.Contains(name, "@") {
		return a.findLoginAddress(ctx, name)
	}
	err := a.DB.QueryRowContext(ctx, "SELECT account_id FROM login_identifier WHERE name=? AND active_slot IS NOT NULL", name).Scan(&id)
	return id, err
}

func (Authority) CheckLogin(ctx context.Context, tx *sql.Tx, name string, id uuid.UUID) error {
	var bound uuid.UUID
	var err error
	if strings.Contains(name, "@") {
		err = tx.QueryRowContext(ctx, "SELECT account_id FROM email_claim WHERE kind='bound' AND normalized=?", name).Scan(&bound)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT account_id FROM login_identifier WHERE name=? AND active_slot IS NOT NULL", name).Scan(&bound)
	}
	if errors.Is(err, sql.ErrNoRows) || (err == nil && bound != id) {
		return engine.ErrGrant
	}
	return err
}

func (Authority) LockAccount(ctx context.Context, tx *sql.Tx, id uuid.UUID) (uint64, bool, error) {
	var epoch uint64
	var active bool
	err := tx.QueryRowContext(ctx, "SELECT auth_epoch,state='active' AND NOT frozen FROM account WHERE id=? FOR UPDATE", id[:]).Scan(&epoch, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, engine.ErrGrant
	}
	return epoch, active, err
}

func (Authority) PlatformLoginEligible(ctx context.Context, tx *sql.Tx, id uuid.UUID) (bool, error) {
	var eligible bool
	err := tx.QueryRowContext(ctx, "SELECT kind IN (?,?) FROM account WHERE id=?", Standard, CrossBase, id[:]).Scan(&eligible)
	return eligible, err
}

func (Authority) LockRegistration(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	var marker int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM app_registration WHERE id=? FOR UPDATE", id[:]).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return engine.ErrGrant
	}
	return err
}

func (Authority) ApplicationLaunchPolicy(ctx context.Context, tx *sql.Tx, id, registration uuid.UUID) (uint64, bool, error) {
	var base uuid.UUID
	var version uint64
	var available bool
	err := tx.QueryRowContext(ctx, `SELECT r.base_id,r.version,COALESCE((`+entitlement.RegistrationAvailable+`),FALSE)
		FROM app_registration r JOIN organization o ON o.id=r.base_id WHERE r.id=?`,
		registration[:]).Scan(&base, &version, &available)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, engine.ErrGrant
	}
	if err != nil || !available {
		return version, false, err
	}
	eligible, err := entitlement.Eligible(ctx, tx, id, registration, base)
	return version, eligible, err
}

func (a Authority) findLoginAddress(ctx context.Context, name string) (uuid.UUID, error) {
	var id uuid.UUID
	err := a.DB.QueryRowContext(ctx, "SELECT account_id FROM email_claim WHERE normalized=? AND kind='bound'", name).Scan(&id)
	return id, err
}

func LockAll(ctx context.Context, tx *sql.Tx, ids ...uuid.UUID) error {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, id := range slices.Compact(ids) {
		if id == uuid.Nil {
			continue
		}
		if err := Lock(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func Lock(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	var marker int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM account WHERE id=? FOR UPDATE", id[:]).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return authenticator.ErrMissing
	}
	return err
}

func InvalidateCredentials(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	for _, query := range []string{
		"UPDATE account SET version=version+1,auth_epoch=auth_epoch+1,session_epoch=session_epoch+1 WHERE id=?",
		"UPDATE credential_action SET cancelled_at=UTC_TIMESTAMP(6) WHERE account_id=? AND live_slot=1",
		"UPDATE management_session SET ended_at=UTC_TIMESTAMP(6) WHERE account_id=? AND ended_at IS NULL",
		"UPDATE sso_session SET ended_at=UTC_TIMESTAMP(6) WHERE account_id=? AND ended_at IS NULL",
	} {
		if _, err := tx.ExecContext(ctx, query, id[:]); err != nil {
			return err
		}
	}
	return nil
}
