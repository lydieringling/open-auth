package platform

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"strings"

	"unicode/utf8"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/account"

	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type PositionEntry struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Enabled bool      `json:"enabled"`
	Version uint64    `json:"version,string"`
}

type PositionCatalog struct {
	Entries []PositionEntry `json:"entries"`
	CanEdit bool            `json:"can_edit"`
}

func (p *Service) Positions(ctx context.Context, a session.Actor, org uuid.UUID) (PositionCatalog, error) {
	var out PositionCatalog
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	if _, err := organization.RequireDuty(ctx, tx, a, org); err != nil {
		return out, err
	}
	path, err := organization.Hierarchy(ctx, tx, org)
	if err != nil {
		return out, err
	}
	base := path[0].ID
	out.CanEdit = org == base && path[0].State == "active"
	out.Entries = []PositionEntry{}
	rows, err := tx.QueryContext(ctx, "SELECT id,code,name,enabled,version FROM position_entry WHERE base_id=? ORDER BY code", base[:])
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry PositionEntry
		if err := rows.Scan(&entry.ID, &entry.Code, &entry.Name, &entry.Enabled, &entry.Version); err != nil {
			return out, err
		}
		out.Entries = append(out.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	return out, tx.Commit()
}

type PositionWrite struct {
	ID      uuid.UUID `json:"position_id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Enabled *bool     `json:"enabled"`
	Version uint64    `json:"expected_version,string"`
	Reason  string    `json:"reason"`
}

var positionCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,31}$`)

func (p *Service) SavePosition(ctx context.Context, a session.Actor, base uuid.UUID, key string, in PositionWrite) (operation.Result, error) {
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.ToUpper(strings.TrimSpace(in.Code))
	create := in.ID == uuid.Nil
	if base == uuid.Nil || in.Name == "" || utf8.RuneCountInString(in.Name) > 160 || in.Enabled == nil ||
		!operation.ValidReason(in.Reason) || (create && (!positionCode.MatchString(in.Code) || in.Version != 0)) ||
		(!create && (in.Code != "" || in.Version == 0)) {
		return operation.Result{}, engine.ErrInput
	}
	const action = "position_save"
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, struct {
		Base uuid.UUID
		PositionWrite
	}{base, in}, func(ctx context.Context, tx *sql.Tx) error {
		dbx.RequestAudit(ctx).ScopeOrg = base
		org, _, err := organization.Lock(ctx, tx, base, true)
		if err != nil {
			return err
		}
		if org.Kind != "base" {
			return authenticator.ErrForbidden
		}
		if _, err := organization.RequireDuty(ctx, tx, a, base); err != nil {
			return err
		}
		locks := []uuid.UUID{a.ID}
		if err := account.LockAll(ctx, tx, locks...); err != nil {
			return err
		}
		if err := session.RecheckActor(ctx, tx, a); err != nil {
			return err
		}
		_, err = organization.RequireDuty(ctx, tx, a, base)
		return err
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		id, code := in.ID, in.Code
		if create {
			id = uuid.New()
			if _, err := tx.ExecContext(ctx, "INSERT INTO position_entry (id,base_id,code,name,enabled) VALUES (?,?,?,?,?)",
				id[:], base[:], code, in.Name, *in.Enabled); err != nil {
				return operation.Result{}, operation.DomainError(err)
			}
		} else {
			var version uint64
			var oldName string
			var enabled bool
			if err := tx.QueryRowContext(ctx, "SELECT code,version,name,enabled FROM position_entry WHERE id=? AND base_id=?", id[:], base[:]).
				Scan(&code, &version, &oldName, &enabled); err != nil {
				return operation.Result{}, operation.DomainError(err)
			}
			if version != in.Version {
				return operation.Result{}, authenticator.ErrVersion
			}
			if oldName == in.Name && enabled == *in.Enabled {
				return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version, 10)}, nil
			}
			if _, err := tx.ExecContext(ctx, "UPDATE position_entry SET name=?,enabled=?,version=version+1 WHERE id=?", in.Name, *in.Enabled, id[:]); err != nil {
				return operation.Result{}, err
			}

		}
		if err := operation.Audit(ctx, tx, a.ID, base, uuid.Nil, uuid.Nil, op, action, in.Reason); err != nil {
			return operation.Result{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(safe_details,'$.position_id',?,'$.code',?,
			'$.name',?,'$.enabled',CAST(? AS JSON),'$.version',?) WHERE operation_id=? AND action=?`, id.String(), code, in.Name,
			strconv.FormatBool(*in.Enabled), strconv.FormatUint(in.Version+1, 10), op[:], action); err != nil {
			return operation.Result{}, err
		}
		return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(in.Version+1, 10)},
			nil
	})
}

func lockRosterWriter(ctx context.Context, tx *sql.Tx, a session.Actor, org, member uuid.UUID) error {
	audit := dbx.RequestAudit(ctx)
	audit.ActingOrg, audit.ScopeOrg, audit.Subject = org, org, member
	if err := account.LockAll(ctx, tx, a.ID, member); err != nil {
		return err
	}
	if err := session.RecheckActor(ctx, tx, a); err != nil {
		return err
	}
	_, err := organization.RequireDuty(ctx, tx, a, org)
	return err
}
