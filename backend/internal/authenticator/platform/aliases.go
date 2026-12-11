package platform

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type AliasChange struct {
	Alias    *string `json:"login_alias"`
	Password string  `json:"current_password"`
	Version  uint64  `json:"expected_version,string"`
}

type ManagedAliasChange struct {
	AliasChange
	Reason string `json:"reason"`
}

func (p *Service) ChangeAlias(ctx context.Context, a session.Actor, key string, in AliasChange) (operation.Result, error) {
	if a.System {
		return operation.Result{}, authenticator.ErrForbidden
	}
	kind := account.Standard
	if a.CrossBase {
		kind = account.CrossBase
	}
	return p.changeAlias(ctx, a, a.ID, key, in, "", kind)
}

func (p *Service) ManageAlias(ctx context.Context, a session.Actor, id uuid.UUID, key string, in ManagedAliasChange) (operation.Result, error) {
	if !a.System || id == a.ID {
		return operation.Result{}, authenticator.ErrForbidden
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !operation.ValidReason(in.Reason) {
		return operation.Result{}, engine.ErrInput
	}
	return p.changeAlias(ctx, a, id, key, in.AliasChange, in.Reason, account.CrossBase)
}

func (p *Service) changeAlias(ctx context.Context, a session.Actor, id uuid.UUID, key string, in AliasChange, reason, kind string) (operation.Result, error) {
	dbx.RequestAudit(ctx).Subject = id
	if id == uuid.Nil || in.Alias == nil || in.Version == 0 || !operation.ValidKey(key) {
		return operation.Result{}, engine.ErrInput
	}
	name, err := account.NormalizeAlias(*in.Alias)
	if err != nil {
		return operation.Result{}, err
	}
	const action = "change_login_alias"
	proof, err := p.engine.CheckCurrentPassword(ctx, a.ID, in.Password, action)
	if err != nil {
		return operation.Result{}, err
	}
	input := struct {
		Target       uuid.UUID
		Name, Reason string
		Version      uint64
	}{id, name, reason, in.Version}
	var version uint64
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, input, func(ctx context.Context, tx *sql.Tx) error {
		if err := account.LockAll(ctx, tx, a.ID, id); err != nil {
			return err
		}
		if err := session.RecheckActor(ctx, tx, a); err != nil {
			return err
		}
		var targetKind string
		if err := tx.QueryRowContext(ctx, `SELECT kind,version FROM account WHERE id=?`, id[:]).Scan(&targetKind, &version); err != nil {
			return err
		}
		if targetKind != kind {
			return authenticator.ErrForbidden
		}
		return p.engine.CheckPasswordProof(ctx, tx, a.ID, proof)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		if version != in.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		var old string
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT name FROM login_identifier WHERE account_id=? AND active_slot=2),'')`, id[:]).Scan(&old); err != nil {
			return operation.Result{}, err
		}
		if name == old {
			return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version, 10)}, nil
		}
		if err := account.SetAlias(ctx, tx, id, name); err != nil {
			return operation.Result{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE account SET version=version+1 WHERE id=?`, id[:]); err != nil {
			return operation.Result{}, err
		}
		log := memberactivity.Log{Operation: op, Actor: a.ID}
		if err := log.Record(ctx, tx, id, memberactivity.Change{Category: "credential", Action: action, Result: "changed",
			Before: memberactivity.Text(old), After: memberactivity.Text(name)}); err != nil {
			return operation.Result{}, err
		}
		return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version+1, 10)},
			operation.Audit(ctx, tx, a.ID, uuid.Nil, id, uuid.Nil, op, action, reason)
	})
}
