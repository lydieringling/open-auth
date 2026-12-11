package application

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/entitlement"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/config"
	"open-auth/internal/dbx"
)

func (p *Service) StartLaunch(ctx context.Context, a session.Actor, id uuid.UUID) (string, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return "", err
	}
	r, err := lockRegistration(ctx, tx, id)
	if errors.Is(err, authenticator.ErrMissing) {
		return "", authenticator.ErrForbidden
	}
	if err != nil {
		return "", err
	}
	var uri string
	var available bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(r.launch_uri,''),COALESCE((`+entitlement.RegistrationAvailable+`) AND c.enabled,FALSE)
		FROM account a JOIN app_registration r ON r.id=? JOIN organization o ON o.id=r.base_id
		JOIN oidc_client c ON c.registration_id=r.id WHERE a.id=? AND (a.kind='cross_base' OR a.home_base_id=r.base_id)`,
		r.id[:], a.ID[:]).Scan(&uri, &available)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !available) {
		return "", authenticator.ErrForbidden
	}
	if err != nil {
		return "", err
	}
	target := config.LaunchURL(uri, p.allowLoopback)
	if target == nil {
		return "", authenticator.ErrForbidden
	}
	eligible, err := entitlement.Eligible(ctx, tx, a.ID, id, r.base)
	if err != nil {
		return "", err
	}
	if !eligible {
		return "", authenticator.ErrForbidden
	}
	ref, err := p.engine.CreateLaunch(ctx, tx, a.ID, a.SID, a.Session, id, r.version)
	if err != nil {
		return "", err
	}
	if err := dbx.Audit(ctx, tx, a.ID, id, "launch_application", "success", "OK"); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	params := target.Query()
	params.Set(config.LaunchParameter, ref)
	target.RawQuery = params.Encode()
	return target.String(), nil
}
