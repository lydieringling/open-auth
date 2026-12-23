package memberfeed

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/personnel"
	"slices"
	"time"
)

type Slice struct {
	personnel.Interval
	Fields map[string]personnel.Field `json:"fields"`
}
type Projection struct {
	Person  uuid.UUID                  `json:"person_id"`
	At      time.Time                  `json:"as_of,omitzero"`
	Fields  map[string]personnel.Field `json:"fields"`
	History []Slice                    `json:"history"`
	Version string                     `json:"version"`
}
type relation struct {
	personnel.Interval
	id, org uuid.UUID
	active  bool
}

const scope = `WITH RECURSIVE scoped(id) AS (
 SELECT o.id FROM app_directory d JOIN JSON_TABLE(d.root_ids,'$[*]' COLUMNS(root CHAR(36) PATH '$')) ids JOIN organization o ON o.id=UUID_TO_BIN(ids.root) WHERE d.registration_id=?
 UNION DISTINCT SELECT o.id FROM organization o JOIN scoped p ON p.id=o.parent_id)
 `
const available = ` FROM membership m JOIN scoped s ON s.id=m.org_id JOIN account a ON a.id=m.account_id
 JOIN organization o ON o.id=m.org_id JOIN app_registration r ON r.id=? AND r.base_id=a.home_base_id
 WHERE a.kind='standard' AND NOT EXISTS(SELECT 1 FROM system_admin sa WHERE sa.account_id=a.id) `

func People(ctx context.Context, tx *sql.Tx, reg uuid.UUID, p Policy, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	p, e := ResolvePersonnelOrganizations(ctx, tx, p)
	if e != nil {
		return nil, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return nil, e
	}
	rows, e := tx.QueryContext(ctx, scope+"SELECT DISTINCT m.account_id"+available+` AND m.account_id>? AND (
 (o.state='active' AND m.live_slot=1 AND m.started_at<=UTC_TIMESTAMP(6) AND JSON_CONTAINS(?,JSON_QUOTE(BIN_TO_UUID(m.org_id)),'$.org_ids'))
 OR (JSON_CONTAINS(?,JSON_QUOTE(BIN_TO_UUID(m.org_id)),'$.history_org_ids') AND ?<UTC_TIMESTAMP(6) AND m.started_at<UTC_TIMESTAMP(6) AND (m.ended_at IS NULL OR m.ended_at>?) AND (? IS NULL OR m.started_at<?)))
 ORDER BY m.account_id LIMIT ?`, reg[:], reg[:], after[:], raw, raw, p.From, p.From, p.Until, p.Until, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
func Hash(v any) string {
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func Project(ctx context.Context, tx *sql.Tx, reg, auth, id, mid uuid.UUID, p Policy, sync bool, asOf *time.Time, window *personnel.Interval) (Projection, error) {
	out := Projection{Person: id}
	p, err := ResolvePersonnelOrganizations(ctx, tx, p)
	if err != nil {
		return out, err
	}
	var now time.Time
	if err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&now); err != nil {
		return out, err
	}
	if asOf != nil && asOf.After(now) {
		return out, authenticator.ErrForbidden
	}
	rows, err := tx.QueryContext(ctx, scope+"SELECT m.id,m.org_id,m.started_at,m.ended_at,o.state='active'"+available+" AND m.account_id=? ORDER BY m.id", reg[:], reg[:], id[:])
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var rels []relation
	for rows.Next() {
		var r relation
		if err = rows.Scan(&r.id, &r.org, &r.From, &r.Until, &r.active); err != nil {
			return out, err
		}
		if mid == uuid.Nil || mid == r.id {
			rels = append(rels, r)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	t, _, err := personnel.Load(ctx, tx, id)
	if err != nil {
		return out, err
	}
	var missing []string
	var date, staff bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(source_kind='employment'),0),COALESCE(MAX(source_kind='staff'),0) FROM personnel_candidate WHERE person_id=? AND state IN ('pending','conflict')`, id[:]).Scan(&date, &staff)
	if err != nil {
		return out, err
	}
	if date {
		missing = append(missing, "employment_start")
	}
	if staff {
		missing = append(missing, "staff_number")
	}
	fields := p.Read
	if sync {
		fields = p.Subscribe
	}
	project := func(at time.Time, history bool) map[string]personnel.Field {
		var ids []uuid.UUID
		for _, r := range rels {
			if !r.Covers(at) {
				continue
			}
			if history {
				if !slices.Contains(p.History, r.org) || p.From == nil || at.Before(*p.From) || p.Until != nil && !at.Before(*p.Until) {
					continue
				}
			} else if !r.active || !slices.Contains(p.Orgs, r.org) {
				continue
			}
			ids = append(ids, r.id)
		}
		if len(ids) == 0 {
			return nil
		}
		return t.Project(at, fields, ids, missing)
	}
	if window == nil {
		out.At = now
		if asOf != nil {
			out.At = asOf.UTC()
		}
		out.Fields = project(out.At, asOf != nil)
	}
	if asOf == nil && len(p.History) > 0 {
		end := now
		if p.Until != nil && p.Until.Before(end) {
			end = *p.Until
		}
		start := *p.From
		if window != nil {
			if window.From.After(start) {
				start = window.From
			}
			if window.Until != nil && window.Until.Before(end) {
				end = *window.Until
			}
		}
		cuts := []time.Time{start, end}
		for _, x := range t.Boundaries() {
			if x.After(start) && x.Before(end) {
				cuts = append(cuts, x)
			}
		}
		for _, r := range rels {
			if r.From.After(start) && r.From.Before(end) {
				cuts = append(cuts, r.From)
			}
			if r.Until != nil && r.Until.After(start) && r.Until.Before(end) {
				cuts = append(cuts, *r.Until)
			}
		}
		if start.Before(end) {
			slices.SortFunc(cuts, time.Time.Compare)
			cuts = slices.CompactFunc(cuts, time.Time.Equal)
			for i, u := range cuts[1:] {
				m := project(cuts[i], true)
				if len(m) == 0 {
					continue
				}
				n := len(out.History)
				if n > 0 && out.History[n-1].Until.Equal(cuts[i]) && Hash(m) == Hash(out.History[n-1].Fields) {
					out.History[n-1].Until = &u
					continue
				}
				out.History = append(out.History, Slice{personnel.Interval{From: cuts[i], Until: &u}, m})
			}
		}
	}
	if len(out.Fields) == 0 && len(out.History) == 0 {
		return out, authenticator.ErrMissing
	}
	stable := slices.Clone(out.History)
	if n := len(stable); n > 0 && stable[n-1].Until.Equal(now) {
		stable[n-1].Until = nil
	}
	out.Version = Hash([]any{reg, auth, id, out.Fields, stable})
	return out, nil
}

func Track(ctx context.Context, tx *sql.Tx, reg uuid.UUID, out Projection, sent bool) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO personnel_replica(registration_id,person_id,visible_hash,sent) VALUES(?,?,?,?) AS v
 ON DUPLICATE KEY UPDATE visible_hash=v.visible_hash,sent=personnel_replica.sent OR v.sent`, reg[:], out.Person[:], out.Version, sent)
	return err
}
func Personnel(ctx context.Context, tx *sql.Tx, person uuid.UUID) error {
	return publishPersonnel(ctx, tx, person, uuid.Nil, nil)
}

// A relation correction can remove time that was visible before the write.
// Reuse the same directory intersection and clip the prior span independently.
func changedCoverage(ctx context.Context, tx *sql.Tx, reg, changedRelation uuid.UUID, p Policy, prior *personnel.Interval, out Projection) ([]personnel.Interval, error) {
	var ranges []personnel.Interval
	for _, part := range out.History {
		ranges = append(ranges, part.Interval)
	}
	if prior != nil && p.From != nil {
		orgs, err := HistoryOrganizations(ctx, tx, p)
		if err != nil {
			return nil, err
		}
		var org uuid.UUID
		err = tx.QueryRowContext(ctx, scope+"SELECT m.org_id"+available+" AND m.id=?", reg[:], reg[:], changedRelation[:]).Scan(&org)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if err == nil && slices.Contains(orgs, org) {
			span, ok := p.Clip(*prior)
			if span.Until == nil || span.Until.After(out.At) {
				span.Until = &out.At
			}
			if ok && span.Valid() {
				ranges = append(ranges, span)
			}
		}
	}
	slices.SortFunc(ranges, func(a, b personnel.Interval) int { return a.From.Compare(b.From) })
	var merged []personnel.Interval
	for _, span := range ranges {
		if n := len(merged); n > 0 && !span.From.After(*merged[n-1].Until) {
			if span.Until.After(*merged[n-1].Until) {
				merged[n-1].Until = span.Until
			}
		} else {
			merged = append(merged, span)
		}
	}
	return merged, nil
}

func publishPersonnel(ctx context.Context, tx *sql.Tx, person, changedRelation uuid.UUID, prior *personnel.Interval) error {
	return each(ctx, tx, HRStream, func(id uuid.UUID, p Policy) error {
		if p.Expires != nil && !time.Now().Before(*p.Expires) {
			return nil // The expiry worker or status request clears the retired stream.
		}
		var auth uuid.UUID
		var old string
		var sent bool
		err := tx.QueryRowContext(ctx, `SELECT p.authorization,COALESCE(r.visible_hash,''),COALESCE(r.sent,0) FROM stream_policy p LEFT JOIN personnel_replica r ON r.registration_id=p.registration_id AND r.person_id=? WHERE p.registration_id=? AND p.stream='personnel'`, person[:], id[:]).Scan(&auth, &old, &sent)
		if err != nil {
			return err
		}
		out, err := Project(ctx, tx, id, auth, person, uuid.Nil, p, true, nil, nil)
		if err == authenticator.ErrMissing {
			if old == "" {
				return nil
			}
			if !sent {
				return Reset(ctx, tx, id, HRStream, uuid.Nil, 0)
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM personnel_replica WHERE registration_id=? AND person_id=?", id[:], person[:]); err != nil {
				return err
			}
			ranges, err := changedCoverage(ctx, tx, id, changedRelation, p, prior, out)
			if err != nil {
				return err
			}
			return appendEvent(ctx, tx, id, Event{Stream: HRStream, Person: person, Type: "personnel_removed", Ranges: ranges})
		}
		if err != nil || out.Version == old {
			return err
		}
		if err = Track(ctx, tx, id, out, false); err != nil {
			return err
		}
		ranges, err := changedCoverage(ctx, tx, id, changedRelation, p, prior, out)
		if err != nil {
			return err
		}
		return appendEvent(ctx, tx, id, Event{Stream: HRStream, Person: person, Type: "personnel_changed", Version: out.Version, Ranges: ranges})
	})
}

// Seed records the authorized hashes under the start barrier. Changes to
// hidden fields before a person's first page must not generate events.
func Seed(ctx context.Context, tx *sql.Tx, reg, auth uuid.UUID, p Policy) error {
	p, err := ResolvePersonnelOrganizations(ctx, tx, p)
	if err != nil {
		return err
	}
	var after uuid.UUID
	for {
		people, e := People(ctx, tx, reg, p, after, 100)
		if e != nil {
			return e
		}
		for _, id := range people {
			v, e := Project(ctx, tx, reg, auth, id, uuid.Nil, p, true, nil, nil)
			if e != nil {
				return e
			}
			if e = Track(ctx, tx, reg, v, false); e != nil {
				return e
			}
			after = id
		}
		if len(people) < 100 {
			return nil
		}
	}
}

// Due limits the recovery signal to people in this registration's coverage.
func Due(ctx context.Context, tx *sql.Tx, reg, base uuid.UUID, p Policy) (bool, error) {
	p, e := ResolvePersonnelOrganizations(ctx, tx, p)
	if e != nil {
		return false, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return false, e
	}
	var due bool
	e = tx.QueryRowContext(ctx, scope+"SELECT EXISTS(SELECT 1"+available+` AND
 (EXISTS(SELECT 1 FROM personnel_request q WHERE q.person_id=m.account_id AND q.base_id=? AND q.state='scheduled' AND q.effective_at<=UTC_TIMESTAMP(6))
 OR EXISTS(SELECT 1 FROM personnel_root pr WHERE pr.person_id=m.account_id AND pr.base_id=? AND pr.next_boundary<=UTC_TIMESTAMP(6)))
 AND ((o.state='active' AND m.live_slot=1 AND m.started_at<=UTC_TIMESTAMP(6) AND JSON_CONTAINS(?,JSON_QUOTE(BIN_TO_UUID(m.org_id)),'$.org_ids'))
 OR (JSON_CONTAINS(?,JSON_QUOTE(BIN_TO_UUID(m.org_id)),'$.history_org_ids') AND ?<UTC_TIMESTAMP(6) AND m.started_at<UTC_TIMESTAMP(6) AND (m.ended_at IS NULL OR m.ended_at>?) AND (? IS NULL OR m.started_at<?))))`, reg[:], reg[:], base[:], base[:], raw, raw, p.From, p.From, p.Until, p.Until).Scan(&due)
	return due, e
}
