package platform

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/directory"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type MembershipRevision struct {
	Version    uint64     `json:"version,string"`
	ValidFrom  time.Time  `json:"valid_from"`
	ValidUntil *time.Time `json:"valid_until,omitempty"`
	RecordedAt time.Time  `json:"recorded_at"`
	Actor      *uuid.UUID `json:"actor_id,omitempty"`
	Operation  *uuid.UUID `json:"operation_id,omitempty"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason"`
}

type RosterRelationship struct {
	ID           uuid.UUID            `json:"id"`
	Organization uuid.UUID            `json:"organization_id"`
	Name         string               `json:"organization"`
	Current      bool                 `json:"current"`
	Revisions    []MembershipRevision `json:"revisions"`
}

func (p *Service) MembershipHistory(ctx context.Context, a session.Actor, org, member uuid.UUID, at *time.Time) ([]RosterRelationship, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return nil, err
	}
	if _, err := organization.RequireDuty(ctx, tx, a, org); err != nil {
		return nil, err
	}
	if !a.System {
		var related bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM membership WHERE org_id=? AND account_id=?)",
			org[:], member[:]).Scan(&related); err != nil {
			return nil, err
		}
		if !related {
			return nil, authenticator.ErrMissing
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.org_id,g.name,m.live_slot IS NOT NULL AND m.started_at<=UTC_TIMESTAMP(6),
		v.version,v.valid_from,v.valid_until,v.recorded_at,v.actor_id,v.operation_id,v.source,v.reason
		FROM membership m JOIN organization g ON g.id=m.org_id JOIN membership_revision v ON v.membership_id=m.id
		WHERE m.account_id=? AND (? IS NULL OR m.org_id=?) AND
		(? IS NULL OR (m.started_at<=? AND (m.ended_at IS NULL OR m.ended_at>?)))
		ORDER BY m.ended_at IS NULL DESC,m.started_at DESC,m.id,v.version DESC`,
		member[:], dbx.NullableID(org), org[:], at, at, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RosterRelationship{}
	byID := map[uuid.UUID]int{}
	for rows.Next() {
		var relation RosterRelationship
		var revision MembershipRevision
		if err := rows.Scan(&relation.ID, &relation.Organization, &relation.Name, &relation.Current,
			&revision.Version, &revision.ValidFrom, &revision.ValidUntil, &revision.RecordedAt, &revision.Actor,
			&revision.Operation, &revision.Source, &revision.Reason); err != nil {
			return nil, err
		}
		index, exists := byID[relation.ID]
		if !exists {
			index = len(out)
			byID[relation.ID] = index

			out = append(out, relation)
		}
		out[index].Revisions = append(out[index].Revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	if err := dbx.AuditRead(ctx, tx, a.ID, org, member, uuid.Nil, "membership_history"); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

type MembershipHistoryWrite struct {
	Org        uuid.UUID  `json:"acting_org_id"`
	Account    uuid.UUID  `json:"account_id"`
	Membership uuid.UUID  `json:"membership_id"`
	Version    uint64     `json:"expected_version,string"`
	ValidFrom  time.Time  `json:"valid_from"`
	ValidUntil *time.Time `json:"valid_until"`
	Reason     string     `json:"reason"`
}

func (p *Service) CorrectMembership(ctx context.Context, a session.Actor, key string, in MembershipHistoryWrite) (operation.Result, error) {
	create := in.Membership == uuid.Nil
	in.ValidFrom = in.ValidFrom.UTC().Truncate(time.Microsecond)
	if in.ValidUntil != nil {
		value := in.ValidUntil.UTC().Truncate(time.Microsecond)
		in.ValidUntil = &value
	}
	if in.Org == uuid.Nil || in.Account == uuid.Nil || in.ValidFrom.Year() < 1000 ||
		(in.ValidUntil != nil && !in.ValidUntil.After(in.ValidFrom)) || !operation.ValidReason(in.Reason) ||
		(create && (in.Version != 0 || in.ValidUntil == nil)) || (!create && in.Version == 0) {
		return operation.Result{}, engine.ErrInput
	}
	const action = "membership_history_correct"
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, in, func(ctx context.Context, tx *sql.Tx) error {
		_, base, err := organization.Lock(ctx, tx, in.Org, false)
		if err != nil {
			return err
		}
		if err := lockRosterWriter(ctx, tx, a, in.Org, in.Account); err != nil {
			return err
		}
		var eligible bool
		if err := tx.QueryRowContext(ctx, `SELECT home_base_id<=>? AND kind='standard' AND
			NOT EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id) FROM account a WHERE id=?`,
			base[:], in.Account[:]).Scan(&eligible); err != nil {
			return err
		}
		if !eligible {
			return authenticator.ErrForbidden
		}
		return nil
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		id := in.Membership
		var now time.Time
		if err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&now); err != nil {
			return operation.Result{}, err
		}
		if in.ValidFrom.After(now) || (in.ValidUntil != nil && in.ValidUntil.After(now)) {
			return operation.Result{}, engine.ErrInput
		}
		if !create {
			var oldFrom time.Time
			var oldUntil *time.Time
			var version uint64
			if err := tx.QueryRowContext(ctx, `SELECT started_at,ended_at,
				(SELECT MAX(version) FROM membership_revision v WHERE v.membership_id=m.id) FROM membership m
				WHERE id=? AND account_id=? AND org_id=?`, id[:], in.Account[:], in.Org[:]).Scan(&oldFrom, &oldUntil, &version); err != nil {
				return operation.Result{}, operation.DomainError(err)
			}
			if version != in.Version {
				return operation.Result{}, authenticator.ErrVersion
			}
			if (oldUntil == nil) != (in.ValidUntil == nil) {
				return operation.Result{}, authenticator.ErrConflict
			}
			if oldFrom.Equal(in.ValidFrom) && (oldUntil == nil || oldUntil.Equal(*in.ValidUntil)) {
				return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(version, 10)}, nil
			}
		}
		var conflict bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM membership WHERE account_id=? AND org_id=? AND id<>?
			AND (? IS NULL OR started_at<?) AND (ended_at IS NULL OR ended_at>?))
			OR EXISTS(SELECT 1 FROM personnel_position WHERE membership_id=?
			AND (valid_from<? OR (? IS NOT NULL AND (valid_until IS NULL OR valid_until>?))))`, in.Account[:], in.Org[:], id[:],
			in.ValidUntil, in.ValidUntil, in.ValidFrom, id[:], in.ValidFrom, in.ValidUntil, in.ValidUntil).Scan(&conflict); err != nil {
			return operation.Result{}, err
		}
		if conflict {
			return operation.Result{}, authenticator.ErrConflict
		}
		source := "correction"
		if create {
			source, id = "backfill", uuid.New()
			if _, err := tx.ExecContext(ctx, "INSERT INTO membership (id,account_id,org_id,started_at,ended_at) VALUES (?,?,?,?,?)",
				id[:], in.Account[:], in.Org[:], in.ValidFrom, in.ValidUntil); err != nil {
				return operation.Result{}, err
			}
		} else if _, err := tx.ExecContext(ctx, "UPDATE membership SET started_at=?,ended_at=? WHERE id=?",
			in.ValidFrom, in.ValidUntil, id[:]); err != nil {
			return operation.Result{}, err
		}
		if err := organization.RecordMembership(ctx, tx, id, organization.MembershipChange{Actor: a.ID, Operation: op, Source: source, Reason: in.Reason}); err != nil {
			return operation.Result{}, err
		}
		if err := operation.Audit(ctx, tx, a.ID, in.Org, in.Account, uuid.Nil, op, action, in.Reason); err != nil {
			return operation.Result{}, err
		}
		log := memberactivity.Log{Operation: op, Actor: a.ID, Org: in.Org}
		if err := log.Record(ctx, tx, in.Account, memberactivity.Change{Category: "organization", Action: action, Result: source}); err != nil {
			return operation.Result{}, err
		}
		if in.ValidUntil == nil {
			if err := directory.Publish(ctx, tx, op, uuid.Nil, directory.AffectedPerson{ID: in.Account}); err != nil {
				return operation.Result{}, err
			}
		}
		return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(in.Version+1, 10)}, nil
	})
}
