package platform

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/directory"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type HireDateChange struct {
	Org     uuid.UUID      `json:"acting_org_id"`
	Date    jsontext.Value `json:"hire_date"`
	Version uint64         `json:"expected_version,string"`
	Reason  string         `json:"reason"`
}

func validHireDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() >= 1000 && date.Format(time.DateOnly) == value
}

func (p *Service) SetHireDate(ctx context.Context, a session.Actor, id uuid.UUID, key string, in HireDateChange) (operation.Result, error) {
	var value *string
	if id == uuid.Nil || in.Version == 0 || !operation.ValidReason(in.Reason) || json.Unmarshal(in.Date, &value) != nil ||
		(value != nil && !validHireDate(*value)) {
		return operation.Result{}, engine.ErrInput
	}
	audit := dbx.RequestAudit(ctx)
	audit.ActingOrg, audit.ScopeOrg, audit.Subject = in.Org, in.Org, id
	const action = "change_hire_date"
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, struct {
		ID    uuid.UUID
		Input HireDateChange
	}{id, in}, func(ctx context.Context, tx *sql.Tx) error {
		if err := organization.LockTargetAccounts(ctx, tx, id, a.ID, in.Org); err != nil {
			return err
		}
		if err := session.RecheckActor(ctx, tx, a); err != nil {
			return err
		}
		_, err := organization.CanManageAccount(ctx, tx, a, id, in.Org)
		return err
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		var old *string
		var exempt bool
		var version uint64
		if err := tx.QueryRowContext(ctx, `SELECT CAST(a.hire_date AS CHAR),a.version,`+account.HireDateExempt+`
			FROM account a WHERE a.id=?`, id[:]).Scan(&old, &version, &exempt); err != nil {
			return operation.Result{}, err
		}
		if version != in.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		if value == nil && !exempt {
			return operation.Result{}, engine.ErrInput
		}
		out := operation.Result{ID: id, Version: strconv.FormatUint(version, 10)}
		if (value == nil && old == nil) || (value != nil && old != nil && *value == *old) {
			return out, nil
		}
		if err := account.SetHireDate(ctx, tx, id, value); err != nil {
			return out, err
		}
		out.Version = strconv.FormatUint(version+1, 10)
		if err := operation.Audit(ctx, tx, a.ID, in.Org, id, uuid.Nil, op, action, in.Reason); err != nil {
			return out, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(safe_details,'$.before',?,'$.after',?)
			WHERE operation_id=? AND action=?`, old, value, op[:], action); err != nil {
			return out, err
		}
		activity := memberactivity.Log{Operation: op, Actor: a.ID, Org: in.Org}
		if err := activity.Record(ctx, tx, id, memberactivity.Change{Category: "identity", Action: action, Result: "changed", Before: old, After: value}); err != nil {
			return out, err
		}
		return out, directory.PublishHireDate(ctx, tx, op, id)
	})
}
