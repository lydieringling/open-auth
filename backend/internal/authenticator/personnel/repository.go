package personnel

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/dbx"
	"time"
)

func Load(ctx context.Context, tx *sql.Tx, id uuid.UUID) (Timeline, uint64, error) {
	var raw []byte
	var version uint64
	var facts Timeline
	err := tx.QueryRowContext(ctx, "SELECT facts,version FROM personnel_root WHERE person_id=?", id[:]).Scan(&raw, &version)
	if err == sql.ErrNoRows {
		return Timeline{}, 0, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &facts)
	}
	return facts, version, err
}
func (t Timeline) Next(now time.Time) *time.Time {
	for _, x := range t.Boundaries() {
		if x.After(now) {
			return &x
		}
	}
	return nil
}
func Save(ctx context.Context, tx *sql.Tx, base, id, request, op uuid.UUID, v uint64, t Timeline, now time.Time) error {
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if v == 0 {
		_, err = tx.ExecContext(ctx, "INSERT INTO personnel_root(person_id,base_id,version,facts,next_boundary) VALUES (?,?,1,?,?)", id[:], base[:], raw, t.Next(now))
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, "UPDATE personnel_root SET version=version+1,facts=?,next_boundary=? WHERE person_id=? AND version=? AND base_id=?", raw, t.Next(now), id[:], v, base[:])
		if err == nil {
			if n, e := res.RowsAffected(); e != nil || n != 1 {
				return authenticator.ErrVersion
			}
		}
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO personnel_revision(person_id,version,facts,request_id,operation_id) VALUES(?,?,?,?,?)", id[:], v+1, raw, dbx.NullableID(request), op[:]); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM personnel_position WHERE person_id=?", id[:]); err != nil {
		return err
	}
	for _, f := range t {
		if f.Kind == "position" && !f.Void && !f.PositionNone {
			x := f.Span()
			if _, err = tx.ExecContext(ctx, "INSERT INTO personnel_position VALUES(?,?,?,?,?)", f.Membership[:], x.From, x.Until, id[:], f.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

func EndMembership(ctx context.Context, tx *sql.Tx, mid, op, actor uuid.UUID, at time.Time) error {
	var id, base uuid.UUID
	if err := tx.QueryRowContext(ctx, "SELECT m.account_id,a.home_base_id FROM membership m JOIN account a ON a.id=m.account_id WHERE m.id=?", mid[:]).Scan(&id, &base); err != nil {
		return err
	}
	facts, v, err := Load(ctx, tx, id)
	if err != nil {
		return err
	}
	changed := false
	for i, f := range facts {
		if f.Void || f.Membership != mid {
			continue
		}
		span := f.Span()
		if span.Until != nil && !at.Before(*span.Until) {
			continue
		}
		if !at.After(span.From) {
			facts[i].Void = true
		} else {
			facts[i].Until = at.UTC().Format(time.RFC3339Nano)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	if err = Save(ctx, tx, base, id, uuid.Nil, op, v, facts, at); err != nil {
		return err
	}
	details := map[string]any{"membership_id": mid, "original_version": v, "result_version": v + 1, "effective_at": at, "fields": []string{"position"}}
	if err = operation.AuditDetails(ctx, tx, actor, base, id, uuid.Nil, op, "personnel_position_end", details); err != nil {
		return err
	}
	return (memberactivity.Log{Operation: op, Actor: actor, Org: base}).Record(ctx, tx, id, memberactivity.Change{
		Category: "personnel", Action: "personnel_position", Result: "ended", Fields: []string{"position"}, EffectiveAt: &at,
	})
}
