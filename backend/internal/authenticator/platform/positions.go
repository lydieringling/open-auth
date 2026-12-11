package platform

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	var affected []directory.AffectedPerson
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
		if !create {
			rows, err := tx.QueryContext(ctx, `SELECT DISTINCT m.account_id FROM position_assignment x
				JOIN position_entry e ON e.id=x.position_id AND e.base_id=? JOIN membership m ON m.id=x.membership_id
				WHERE x.position_id=? AND x.live_slot=1 AND m.live_slot=1`, base[:], in.ID[:])
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					return err
				}
				locks = append(locks, id)
				affected = append(affected, directory.AffectedPerson{ID: id})
			}
			if err := rows.Err(); err != nil {
				return err
			}
		}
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
			if oldName != in.Name {
				log := memberactivity.Log{Operation: op, Actor: a.ID, Org: base}
				for _, person := range affected {
					if err := log.Record(ctx, tx, person.ID, memberactivity.Change{Category: "organization", Action: "membership_position",
						Result: "changed", Before: &oldName, After: &in.Name}); err != nil {
						return operation.Result{}, err
					}
				}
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
			directory.Publish(ctx, tx, op, uuid.Nil, affected...)
	})
}

type MemberPositionWrite struct {
	Org      uuid.UUID `json:"acting_org_id"`
	Position uuid.UUID `json:"position_id"`
	Version  uint64    `json:"expected_version,string"`
	Reason   string    `json:"reason"`
}

func (p *Service) SetMemberPosition(ctx context.Context, a session.Actor, id uuid.UUID, key string, in MemberPositionWrite) (operation.Result, error) {
	if id == uuid.Nil || in.Org == uuid.Nil || in.Version == 0 || !operation.ValidReason(in.Reason) {
		return operation.Result{}, engine.ErrInput
	}
	const action = "membership_position"
	var base, member uuid.UUID
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, struct {
		ID uuid.UUID
		MemberPositionWrite
	}{id, in}, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		_, base, err = organization.Lock(ctx, tx, in.Org, true)
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT account_id FROM membership WHERE id=? AND org_id=?", id[:], in.Org[:]).Scan(&member); err != nil {
			return operation.DomainError(err)
		}
		return lockRosterWriter(ctx, tx, a, in.Org, member)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		var version uint64
		var current bool
		if err := tx.QueryRowContext(ctx, `SELECT position_version,live_slot IS NOT NULL AND started_at<=UTC_TIMESTAMP(6)
			FROM membership WHERE id=?`, id[:]).Scan(&version, &current); err != nil {
			return operation.Result{}, err
		}
		if !current {
			return operation.Result{}, authenticator.ErrConflict
		}
		if version != in.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		var oldID uuid.UUID
		var oldName *string
		if err := tx.QueryRowContext(ctx, `SELECT x.position_id,p.name FROM membership m
			LEFT JOIN position_assignment x ON x.membership_id=m.id AND x.live_slot=1
			LEFT JOIN position_entry p ON p.id=x.position_id WHERE m.id=?`, id[:]).Scan(&oldID, &oldName); err != nil {
			return operation.Result{}, err
		}
		var name string
		if in.Position != uuid.Nil {
			if err := tx.QueryRowContext(ctx, "SELECT name FROM position_entry WHERE id=? AND base_id=? AND enabled",
				in.Position[:], base[:]).Scan(&name); err != nil {
				return operation.Result{}, operation.DomainError(err)
			}
		}
		if oldID == in.Position {
			return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version, 10)}, nil
		}
		var now time.Time
		if err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&now); err != nil {
			return operation.Result{}, err
		}
		if err := organization.EndPosition(ctx, tx, id, organization.MembershipChange{Actor: a.ID, Operation: op, Source: "administrative", Reason: in.Reason, At: now}); err != nil {
			return operation.Result{}, err
		}
		if in.Position != uuid.Nil {
			assignment := uuid.New()
			if _, err := tx.ExecContext(ctx, `INSERT INTO position_assignment
				(id,membership_id,position_id,assigned_name,valid_from,recorded_at,actor_id,operation_id,reason)
				VALUES (?,?,?,?,?,UTC_TIMESTAMP(6),?,?,?)`, assignment[:], id[:], in.Position[:], name, now, a.ID[:], op[:], in.Reason); err != nil {
				return operation.Result{}, err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE membership SET position_version=position_version+1 WHERE id=?", id[:]); err != nil {
			return operation.Result{}, err
		}
		if err := operation.Audit(ctx, tx, a.ID, in.Org, member, uuid.Nil, op, action, in.Reason); err != nil {
			return operation.Result{}, err
		}
		var assigned *string
		if in.Position != uuid.Nil {
			assigned = &name
		}
		log := memberactivity.Log{Operation: op, Actor: a.ID, Org: in.Org}
		if err := log.Record(ctx, tx, member, memberactivity.Change{Category: "organization", Action: action, Result: "changed", Before: oldName, After: assigned}); err != nil {
			return operation.Result{}, err
		}
		return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version+1, 10)},
			directory.Publish(ctx, tx, op, uuid.Nil, directory.AffectedPerson{ID: member})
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
