package platform

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/session"

	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type HRScope struct {
	Org      uuid.UUID `json:"org_id,omitzero"`
	Children bool      `json:"include_children"`
	Fields   []string  `json:"fields"`
	Delegate []string  `json:"delegate,omitempty"`
}
type HRGrant struct {
	ID        uuid.UUID  `json:"id"`
	Base      uuid.UUID  `json:"base_id"`
	Account   uuid.UUID  `json:"account_id"`
	Role      string     `json:"role"`
	Authority uuid.UUID  `json:"authority_id"`
	Scope     HRScope    `json:"scope"`
	From      time.Time  `json:"from"`
	Until     *time.Time `json:"until,omitempty"`
	Version   uint64     `json:"version,string"`
}
type GrantWrite struct {
	HRGrant
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func includes(all, required []string) bool {
	for _, v := range required {
		if !slices.Contains(all, v) {
			return false
		}
	}
	return true
}
func (g HRGrant) covers(ctx context.Context, tx *sql.Tx, org uuid.UUID) bool {
	if g.Scope.Org == uuid.Nil || org == g.Scope.Org {
		return true
	}
	if !g.Scope.Children || org == uuid.Nil {
		return false
	}
	path, err := organization.Hierarchy(ctx, tx, org)
	return err == nil && slices.ContainsFunc(path, func(o organization.Organization) bool { return o.ID == g.Scope.Org })
}

const activeGrants = `SELECT g.id,g.base_id,g.account_id,g.role,g.authority,g.scope,g.valid_from,g.valid_until,g.version
 FROM personnel_grant g JOIN account a ON a.id=g.account_id JOIN organization b ON b.id=g.base_id
 WHERE b.state='active' AND a.state='active' AND NOT a.frozen AND a.kind='standard' AND a.home_base_id=g.base_id
 AND NOT EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id)
 AND g.state='active' AND g.valid_from<=UTC_TIMESTAMP(6) AND (g.valid_until IS NULL OR g.valid_until>UTC_TIMESTAMP(6))
 AND (g.role='lead' OR EXISTS(SELECT 1 FROM personnel_grant l JOIN account h ON h.id=l.account_id
 WHERE l.id=g.authority AND l.role='lead' AND l.state='active' AND h.state='active' AND NOT h.frozen AND h.home_base_id=l.base_id AND h.kind='standard' AND l.base_id=g.base_id
 AND NOT EXISTS(SELECT 1 FROM system_admin sa WHERE sa.account_id=h.id)
 AND l.valid_from<=UTC_TIMESTAMP(6) AND (l.valid_until IS NULL OR l.valid_until>UTC_TIMESTAMP(6)))) `

func hrGrants(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]HRGrant, error) {
	rows, e := tx.QueryContext(ctx, activeGrants+where+" ORDER BY g.id", args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []HRGrant{}
	for rows.Next() {
		var g HRGrant
		var raw []byte
		if e = rows.Scan(&g.ID, &g.Base, &g.Account, &g.Role, &g.Authority, &raw, &g.From, &g.Until, &g.Version); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &g.Scope); e != nil {
			return nil, e
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
func hrGrant(ctx context.Context, tx *sql.Tx, id, who, base uuid.UUID) (HRGrant, error) {
	gs, e := hrGrants(ctx, tx, " AND g.id=? AND g.account_id=? AND g.base_id=?", id[:], who[:], base[:])
	if e != nil {
		return HRGrant{}, e
	}
	if len(gs) != 1 {
		return HRGrant{}, authenticator.ErrForbidden
	}
	return gs[0], nil
}
func lockHR(ctx context.Context, tx *sql.Tx, a session.Actor, base, person uuid.UUID) error {
	if a.System || a.CrossBase || base == uuid.Nil {
		return authenticator.ErrForbidden
	}
	o, _, err := organization.Lock(ctx, tx, base, true)
	if err != nil {
		return err
	}
	if o.Kind != "base" {
		return authenticator.ErrForbidden
	}
	if err = account.LockAll(ctx, tx, a.ID, person); err != nil {
		return err
	}
	if err = session.RecheckActor(ctx, tx, a); err != nil {
		return err
	}
	if person != uuid.Nil {
		return hrTarget(ctx, tx, base, person, false)
	}
	return nil
}
func hrTarget(ctx context.Context, tx *sql.Tx, base, id uuid.UUID, active bool) error {
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account a WHERE a.id=? AND home_base_id=? AND kind='standard' AND
 (NOT ? OR (state='active' AND NOT frozen)) AND NOT EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id))`, id[:], base[:], active).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return authenticator.ErrForbidden
	}
	return nil
}
func hrChange(ctx context.Context, tx *sql.Tx, op, actor, base, recipient, ref uuid.UUID, action, result string) error {
	log := memberactivity.Log{Operation: op, Actor: actor, Org: base}
	return log.Record(ctx, tx, recipient, memberactivity.Change{Category: "personnel", Action: "personnel_" + action, Result: result, Reference: ref})
}
func (p *Service) ChangeHRGrant(ctx context.Context, a session.Actor, key string, in GrantWrite) (operation.Result, error) {
	var out operation.Result
	if in.Account == a.ID || in.Account == uuid.Nil || !operation.ValidReason(in.Reason) || !slices.Contains([]string{"lead", "editor", "reviewer"}, in.Role) || !slices.Contains([]string{"issue", "pause", "revoke"}, in.Action) {
		return out, engine.ErrInput
	}
	var authority uuid.UUID
	var prior HRGrantRecord
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_grant", key, in, func(ctx context.Context, tx *sql.Tx) error {
		if e := lockHR(ctx, tx, a, in.Base, in.Account); e != nil {
			return e
		}
		audit := dbx.RequestAudit(ctx)
		audit.Actor, audit.ScopeOrg, audit.Subject, audit.Action = a.ID, in.Base, in.Account, "personnel_grant_"+in.Action
		audit.SafeDetails = map[string]any{"requested_authority_id": in.Authority, "requested_role": in.Role, "expected_version": in.Version}
		if in.Action != "issue" && in.ID != uuid.Nil {
			record, err := readHRGrantRecord(ctx, tx, in.ID)
			if err != nil && !errors.Is(err, authenticator.ErrMissing) {
				return err
			}
			if err == nil && record.Base == in.Base && record.Account == in.Account {
				prior = record
				audit.SafeDetails["grant_id"] = record.ID
				audit.SafeDetails["grant_role"] = record.Role
				audit.SafeDetails["grant_version"] = record.Version
				audit.SafeDetails["grant_authority_id"] = record.Authority
			}
		}
		if in.Role == "lead" || in.Action == "pause" {
			var err error
			authority, err = organization.ActiveDuty(ctx, tx, a.ID, in.Base)
			return err
		}
		lead, err := hrGrant(ctx, tx, in.Authority, a.ID, in.Base)
		if err != nil {
			return err
		}
		if lead.Role != "lead" || !lead.covers(ctx, tx, in.Scope.Org) || !includes(lead.Scope.Delegate, in.Scope.Fields) || len(in.Scope.Delegate) > 0 ||
			in.Scope.Children && lead.Scope.Org != uuid.Nil && !lead.Scope.Children || in.Action == "issue" && lead.Until != nil && (in.Until == nil || in.Until.After(*lead.Until)) {
			return authenticator.ErrForbidden
		}
		authority = lead.ID
		return nil
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		id := in.ID
		state := "active"
		now, e := dbTime(ctx, tx)
		if e != nil {
			return out, e
		}
		event := hrGrantEvent{operation: op, actor: a.ID, authority: authority, authorityKind: "grant",
			action: "personnel_grant_" + in.Action, reason: in.Reason, reasonCode: "operator_reason", at: now}
		if in.Role == "lead" || in.Action == "pause" {
			event.authorityKind = "base_duty"
		}
		if in.Action == "issue" {
			if err := hrTarget(ctx, tx, in.Base, in.Account, true); err != nil {
				return out, err
			}
			allowed := append(slices.Clone(personnel.Kinds), "history", "files", "export", "audit", "confirm")
			if in.Role != "lead" {
				allowed = allowed[:len(allowed)-1]
			}
			if in.ID != uuid.Nil || in.Version != 0 || !includes(allowed, in.Scope.Fields) || !includes(allowed[:min(9, len(allowed))], in.Scope.Delegate) || in.Role != "lead" && len(in.Scope.Fields) == 0 {
				return out, engine.ErrInput
			}
			if in.Scope.Org != uuid.Nil {
				path, e := organization.Hierarchy(ctx, tx, in.Scope.Org)
				limited := []string{"position", "history", "audit", "export"}
				if e != nil || path[0].ID != in.Base || !includes(limited, in.Scope.Fields) || !includes(limited, in.Scope.Delegate) {
					return out, authenticator.ErrForbidden
				}
			}
			if in.From.IsZero() || in.From.Before(now) {
				in.From = now
			}
			if in.Until != nil && !in.Until.After(in.From) {
				return out, engine.ErrInput
			}
			id = uuid.New()
			raw, e := json.Marshal(in.Scope)
			if e != nil {
				return out, e
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO personnel_grant(id,base_id,account_id,issuer,authority,role,scope,valid_from,valid_until,reason)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, id[:], in.Base[:], in.Account[:], a.ID[:], authority[:], in.Role, raw, in.From.UTC(), in.Until, in.Reason)
			if e != nil {
				return out, e
			}
			in.ID, in.Authority = id, authority
			prior = HRGrantRecord{HRGrant: in.HRGrant, Issuer: a.ID}
			event.at = in.From
		} else {
			state = "revoked"
			if in.Action == "pause" {
				state = "paused"
			}
			if prior.ID == uuid.Nil {
				return out, authenticator.ErrVersion
			}
			res, e := tx.ExecContext(ctx, `UPDATE personnel_grant SET state=?,version=version+1 WHERE id=? AND account_id=? AND base_id=? AND version=? AND role=?
 AND (state='active' OR (state='paused' AND ?='revoked')) AND (role='lead' OR authority=? OR ?='paused')`, state, id[:], in.Account[:], in.Base[:], in.Version, in.Role, state, authority[:], state)
			if e != nil {
				return out, e
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return out, authenticator.ErrVersion
			}
			if prior.Role == "lead" {
				cascade := hrGrantEvent{operation: op, actor: a.ID, authority: id, authorityKind: "grant",
					action: "personnel_grant_pause", reason: "authority_" + state, reasonCode: "authority_" + state, at: now}
				if e = removeAuthority(ctx, tx, id, in.Base, cascade); e != nil {
					return out, e
				}
			}
		}
		if e := recordHRGrantChange(ctx, tx, prior, state, event); e != nil {
			return out, e
		}
		return operation.Result{ID: id, State: state, Version: strconv.FormatUint(in.Version+1, 10)}, syncTasks(ctx, tx, in.Base)
	})
}
func removeAuthority(ctx context.Context, tx *sql.Tx, id, base uuid.UUID, event hrGrantEvent) error {
	grants, e := hrIDs(ctx, tx, "SELECT id FROM personnel_grant WHERE authority=? AND base_id=? AND state='active' ORDER BY id", id[:], base[:])
	if e != nil {
		return e
	}
	for _, delegated := range grants {
		prior, e := readHRGrantRecord(ctx, tx, delegated)
		if e != nil {
			return e
		}
		if e = changeAutomaticHRGrant(ctx, tx, prior, "paused", event); e != nil {
			return e
		}
	}
	leads, e := hrGrants(ctx, tx, " AND g.base_id=? AND g.role='lead'", base[:])
	if e != nil || len(leads) > 0 {
		return e
	}
	admins, e := hrBaseAdmins(ctx, tx, base)
	if e != nil {
		return e
	}
	for who := range admins {
		if e = hrChange(ctx, tx, event.operation, uuid.Nil, base, who, id, "lead_vacancy", "vacant"); e != nil {
			return e
		}
	}
	return nil
}

// Suspension is sticky for delegated grants. Restoring the lead's account
// must not restore an old delegation or a pending task issued under it.
func invalidateHRAccount(ctx context.Context, tx *sql.Tx, base, who, actor, op uuid.UUID) error {
	ids, e := hrIDs(ctx, tx, "SELECT id FROM personnel_grant WHERE account_id=? AND base_id=? AND role='lead' AND state='active'", who[:], base[:])
	if e != nil {
		return e
	}
	now, e := dbTime(ctx, tx)
	if e != nil {
		return e
	}
	event := hrGrantEvent{operation: op, actor: actor, action: "personnel_grant_pause", at: now,
		authorityKind: "account_status", reason: "account_inactive", reasonCode: "account_inactive"}
	for _, id := range ids {
		cascade := event
		cascade.authority = id
		cascade.reason, cascade.reasonCode = "authority_inactive", "authority_inactive"
		if e = removeAuthority(ctx, tx, id, base, cascade); e != nil {
			return e
		}
	}
	ids, e = hrIDs(ctx, tx, "SELECT id FROM personnel_grant WHERE account_id=? AND base_id=? AND role<>'lead' AND state='active' ORDER BY id", who[:], base[:])
	if e != nil {
		return e
	}
	for _, id := range ids {
		prior, e := readHRGrantRecord(ctx, tx, id)
		if e != nil {
			return e
		}
		if e = changeAutomaticHRGrant(ctx, tx, prior, "paused", event); e != nil {
			return e
		}
	}
	return syncTasks(ctx, tx, base)
}
