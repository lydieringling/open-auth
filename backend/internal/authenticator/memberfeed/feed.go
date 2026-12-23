// Package memberfeed serializes each stream's invalidations with its source writes.
package memberfeed

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/personnel"
)

const (
	ProfileStream = "platform_profile"
	HistoryStream = "membership_history"
	HRStream      = "personnel"
	MaxBacklog    = 10000
)

var Streams = []string{ProfileStream, HistoryStream, HRStream}

type Grants struct{ Display, Avatar, Zone bool }

func (g Grants) Fields() []string {
	var f []string
	if g.Display {
		f = append(f, "display_name")
	}
	if g.Avatar {
		f = append(f, "avatar")
	}
	if g.Zone {
		f = append(f, "time_zone")
	}
	return f
}

type Policy struct {
	Read         []string    `json:"read"`
	Subscribe    []string    `json:"subscribe"`
	Orgs         []uuid.UUID `json:"org_ids,omitempty"`
	History      []uuid.UUID `json:"history_org_ids,omitempty"`
	OrgRoots     []uuid.UUID `json:"org_root_ids,omitempty"`
	HistoryRoots []uuid.UUID `json:"history_org_root_ids,omitempty"`
	From         *time.Time  `json:"from,omitempty"`
	Until        *time.Time  `json:"until,omitempty"`
	Expires      *time.Time  `json:"expires_at,omitempty"`
	Purpose      string      `json:"purpose,omitempty"`
	Confirmation uuid.UUID   `json:"confirmation_id,omitzero"`
}
type Event struct {
	Stream     string               `json:"stream"`
	Epoch      uuid.UUID            `json:"epoch"`
	ID         uuid.UUID            `json:"event_id"`
	Sequence   uint64               `json:"seq,string"`
	Type       string               `json:"type"`
	Subject    string               `json:"sub,omitempty"`
	Fields     []string             `json:"changed_fields,omitempty"`
	Org        uuid.UUID            `json:"org_id,omitzero"`
	Membership uuid.UUID            `json:"membership_id,omitzero"`
	Person     uuid.UUID            `json:"person_id,omitzero"`
	Version    string               `json:"version,omitempty"`
	Ranges     []personnel.Interval `json:"ranges,omitempty"`
}

func Barrier(ctx context.Context, tx *sql.Tx, start bool) error {
	lock := " FOR SHARE"
	if start {
		lock = " FOR UPDATE"
	}
	var n int
	return tx.QueryRowContext(ctx, "SELECT singleton FROM member_feed_barrier WHERE singleton=1"+lock).Scan(&n)
}
func Reset(ctx context.Context, tx *sql.Tx, id uuid.UUID, s string, epoch uuid.UUID, recovery uint64) error {
	if _, e := tx.ExecContext(ctx, `UPDATE stream_progress SET epoch=?,recovery_generation=?,high_seq=0,delivered_seq=0,ack_seq=0,start_key=NULL,previous_epoch=NULL WHERE registration_id=? AND (stream=? OR ?='')`, epoch[:], recovery, id[:], s, s); e != nil {
		return e
	}
	if s == HRStream || s == "" {
		if _, e := tx.ExecContext(ctx, "DELETE FROM personnel_replica WHERE registration_id=?", id[:]); e != nil {
			return e
		}
	}
	_, e := tx.ExecContext(ctx, "DELETE FROM stream_event WHERE registration_id=? AND (stream=? OR ?='')", id[:], s, s)
	return e
}
func appendEvent(ctx context.Context, tx *sql.Tx, id uuid.UUID, e Event) error {
	var ack uint64
	err := tx.QueryRowContext(ctx, "SELECT epoch,high_seq,ack_seq FROM stream_progress WHERE registration_id=? AND stream=? FOR UPDATE", id[:], e.Stream).Scan(&e.Epoch, &e.Sequence, &ack)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil || e.Epoch == uuid.Nil {
		return err
	}
	if e.Sequence-ack+1 >= MaxBacklog {
		return Reset(ctx, tx, id, e.Stream, uuid.Nil, 0)
	}
	e.Sequence++
	e.ID = uuid.New()
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE stream_progress SET high_seq=? WHERE registration_id=? AND stream=?", e.Sequence, id[:], e.Stream); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO stream_event VALUES(?,?,?,?,?,UTC_TIMESTAMP(6))", id[:], e.Stream, e.Epoch[:], e.Sequence, body)
	return err
}
func each(ctx context.Context, tx *sql.Tx, s string, fn func(uuid.UUID, Policy) error) error {
	if e := Barrier(ctx, tx, false); e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT f.registration_id,p.policy FROM stream_progress f JOIN stream_policy p USING(registration_id,stream)
 WHERE f.stream=? AND f.epoch<>? ORDER BY f.registration_id FOR UPDATE OF f`, s, uuid.Nil[:])
	if e != nil {
		return e
	}
	defer rows.Close()
	type sub struct {
		id uuid.UUID
		p  Policy
	}
	var all []sub
	for rows.Next() {
		var r sub
		var b []byte
		if e = rows.Scan(&r.id, &b); e != nil {
			return e
		}
		if e = json.Unmarshal(b, &r.p); e != nil {
			return e
		}
		all = append(all, r)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, r := range all {
		if e = fn(r.id, r.p); e != nil {
			return e
		}
	}
	return nil
}
func Profile(ctx context.Context, tx *sql.Tx, account uuid.UUID, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	return each(ctx, tx, ProfileStream, func(id uuid.UUID, p Policy) error {
		e := Event{Stream: ProfileStream, Type: "platform_profile_changed"}
		for _, f := range fields {
			if slices.Contains(p.Subscribe, f) {
				e.Fields = append(e.Fields, f)
			}
		}
		if len(e.Fields) == 0 {
			return nil
		}
		err := tx.QueryRowContext(ctx, `SELECT s.external_subject FROM app_subject s JOIN account a ON a.id=s.account_id WHERE s.registration_id=? AND s.account_id=? AND s.first_admitted_at IS NOT NULL AND a.state='active' AND NOT a.frozen`, id[:], account[:]).Scan(&e.Subject)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		return appendEvent(ctx, tx, id, e)
	})
}
func Refresh(ctx context.Context, tx *sql.Tx, reg, account uuid.UUID, allowed bool) error {
	var s string
	err := tx.QueryRowContext(ctx, "SELECT external_subject FROM app_subject WHERE registration_id=? AND account_id=? AND first_admitted_at IS NOT NULL", reg[:], account[:]).Scan(&s)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if !allowed {
		return Reset(ctx, tx, reg, ProfileStream, uuid.Nil, 0)
	}
	return appendEvent(ctx, tx, reg, Event{Stream: ProfileStream, Type: "platform_profile_refresh", Subject: s})
}

func (p Policy) Clip(x personnel.Interval) (personnel.Interval, bool) {
	if p.From == nil {
		return x, false
	}
	if x.From.Before(*p.From) {
		x.From = *p.From
	}
	if p.Until != nil && (x.Until == nil || x.Until.After(*p.Until)) {
		x.Until = p.Until
	}
	return x, x.Valid()
}
func History(ctx context.Context, tx *sql.Tx, mid uuid.UUID) error {
	var person, org uuid.UUID
	var x personnel.Interval
	var oldStart, oldEnd *time.Time
	err := tx.QueryRowContext(ctx, `SELECT m.account_id,m.org_id,m.started_at,m.ended_at,v.valid_from,v.valid_until
 FROM membership m LEFT JOIN membership_revision v ON v.membership_id=m.id AND v.version=(SELECT MAX(x.version)-1 FROM membership_revision x WHERE x.membership_id=m.id)
 WHERE m.id=?`, mid[:]).Scan(&person, &org, &x.From, &x.Until, &oldStart, &oldEnd)
	if err != nil {
		return err
	}
	err = each(ctx, tx, HistoryStream, func(id uuid.UUID, p Policy) error {
		ids, err := HistoryOrganizations(ctx, tx, p)
		if err != nil {
			return err
		}
		if !slices.Contains(ids, org) {
			return nil
		}
		e := Event{Stream: HistoryStream, Type: "membership_changed", Membership: mid, Org: org}
		if v, ok := p.Clip(x); ok {
			e.Ranges = append(e.Ranges, v)
		}
		if oldStart != nil {
			if v, ok := p.Clip(personnel.Interval{From: *oldStart, Until: oldEnd}); ok {
				e.Ranges = append(e.Ranges, v)
			}
		}
		if len(e.Ranges) == 0 {
			return nil
		}
		return appendEvent(ctx, tx, id, e)
	})
	if err != nil {
		return err
	}
	var prior *personnel.Interval
	if oldStart != nil {
		prior = &personnel.Interval{From: *oldStart, Until: oldEnd}
	}
	return publishPersonnel(ctx, tx, person, mid, prior)
}
