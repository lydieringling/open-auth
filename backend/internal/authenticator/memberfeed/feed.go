// Package memberfeed writes value-free invalidations in the business transaction.
package memberfeed

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/google/uuid"
)

type Policy struct {
	Profile bool        `json:"profile_events"`
	History bool        `json:"history_events"`
	Orgs    []uuid.UUID `json:"history_org_ids"`
	From    *time.Time  `json:"history_from,omitempty"`
	Until   *time.Time  `json:"history_until,omitempty"`
}

type Event struct {
	Sequence   uint64     `json:"seq,string"`
	Type       string     `json:"type"`
	Subject    string     `json:"sub,omitempty"`
	Fields     []string   `json:"changed_fields,omitempty"`
	Org        uuid.UUID  `json:"org_id,omitzero"`
	Membership uuid.UUID  `json:"membership_id,omitzero"`
	From       *time.Time `json:"from,omitempty"`
	Until      *time.Time `json:"until,omitempty"`
}

type Grants struct{ Display, Employee, Avatar, Zone bool }

func (g Grants) Filter(fields []string) []string {
	var out []string
	for _, f := range fields {
		if (f == "display_name" && g.Display) || (f == "employee_number" && g.Employee) || (f == "avatar" && g.Avatar) || (f == "time_zone" && g.Zone) {
			out = append(out, f)
		}
	}
	return out
}

func Barrier(ctx context.Context, tx *sql.Tx, start bool) error {
	lock := " FOR SHARE"
	if start {
		lock = " FOR UPDATE"
	}
	var n int
	return tx.QueryRowContext(ctx, "SELECT singleton FROM member_feed_barrier WHERE singleton=1"+lock).Scan(&n)
}

func Reset(ctx context.Context, tx *sql.Tx, id, epoch uuid.UUID, recovery uint64) error {
	if _, err := tx.ExecContext(ctx, "UPDATE member_feed SET epoch=?,recovery_generation=?,high_seq=0,delivered_seq=0,ack_seq=0 WHERE registration_id=?", epoch[:], recovery, id[:]); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM member_feed_event WHERE registration_id=?", id[:])
	return err
}

// The feed row is locked until commit. Bound even an abandoned subscription.
func appendEvent(ctx context.Context, tx *sql.Tx, id uuid.UUID, e Event) error {
	var ack uint64
	if err := tx.QueryRowContext(ctx, "SELECT high_seq,ack_seq FROM member_feed WHERE registration_id=? FOR UPDATE", id[:]).Scan(&e.Sequence, &ack); err != nil {
		return err
	}
	if e.Sequence-ack >= 10000 {
		return Reset(ctx, tx, id, uuid.Nil, 0)
	}
	e.Sequence++
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE member_feed SET high_seq=? WHERE registration_id=?", e.Sequence, id[:]); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO member_feed_event VALUES (?,?,?,UTC_TIMESTAMP(6))", id[:], e.Sequence, body)
	return err
}

func Profile(ctx context.Context, tx *sql.Tx, account uuid.UUID, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	if err := Barrier(ctx, tx, false); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.registration_id,s.external_subject,r.sync_display_name,r.sync_employee_number,r.sync_avatar,r.sync_time_zone
 FROM app_subject s JOIN member_feed f ON f.registration_id=s.registration_id JOIN app_registration r ON r.id=s.registration_id
 WHERE s.account_id=? AND s.first_admitted_at IS NOT NULL AND f.epoch<>? AND f.policy->'$.profile_events'=TRUE
 ORDER BY f.registration_id FOR UPDATE OF f`, account[:], uuid.Nil[:])
	if err != nil {
		return err
	}
	return publish(ctx, tx, rows, func(id *uuid.UUID) (Event, error) {
		var g Grants
		e := Event{Type: "profile_changed"}
		err := rows.Scan(id, &e.Subject, &g.Display, &g.Employee, &g.Avatar, &g.Zone)
		e.Fields = g.Filter(fields)
		if len(e.Fields) == 0 {
			e.Type = ""
		}
		return e, err
	})
}

// Eligibility loss invalidates the replica without revealing the revoked subject.
// A new admission or restored entitlement requires a fresh projection.
func Refresh(ctx context.Context, tx *sql.Tx, reg, account uuid.UUID, allowed bool) error {
	// Admission and entitlement changes already hold the registration lock shared with baseline start.
	var subject string
	err := tx.QueryRowContext(ctx, `SELECT s.external_subject FROM member_feed f JOIN app_subject s ON f.registration_id=s.registration_id
 WHERE f.registration_id=? AND s.account_id=? AND s.first_admitted_at IS NOT NULL AND f.epoch<>?
 AND f.policy->'$.profile_events'=TRUE FOR UPDATE OF f`, reg[:], account[:], uuid.Nil[:]).Scan(&subject)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if !allowed {
		return Reset(ctx, tx, reg, uuid.Nil, 0)
	}
	return appendEvent(ctx, tx, reg, Event{Type: "profile_refresh", Subject: subject})
}

func History(ctx context.Context, tx *sql.Tx, membership uuid.UUID) error {
	if err := Barrier(ctx, tx, false); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.registration_id,f.policy,m.org_id,m.started_at,m.ended_at,v.valid_from,v.valid_until
 FROM membership m JOIN member_feed f ON JSON_CONTAINS(f.policy->'$.history_org_ids',JSON_QUOTE(BIN_TO_UUID(m.org_id)))
 LEFT JOIN membership_revision v ON v.membership_id=m.id AND v.version=(SELECT MAX(x.version)-1 FROM membership_revision x WHERE x.membership_id=m.id)
 WHERE m.id=? AND f.epoch<>? AND f.policy->'$.history_events'=TRUE ORDER BY f.registration_id FOR UPDATE OF f`, membership[:], uuid.Nil[:])
	if err != nil {
		return err
	}
	return publish(ctx, tx, rows, func(id *uuid.UUID) (Event, error) {
		var raw []byte
		var p Policy
		var oldStart, oldEnd *time.Time
		e := Event{Membership: membership}
		if err := rows.Scan(id, &raw, &e.Org, &e.From, &e.Until, &oldStart, &oldEnd); err != nil {
			return e, err
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return e, err
		}
		// Clip each revision separately. A jump over the authorized interval
		// must not reveal a relationship outside it on both sides.
		current := p.Clip(e.From, e.Until)
		prior := oldStart != nil && p.Clip(oldStart, oldEnd)
		if !current && !prior {
			return e, nil
		}
		if prior {
			if !current || oldStart.Before(*e.From) {
				e.From = oldStart
			}
			if !current || oldEnd == nil || (e.Until != nil && oldEnd.After(*e.Until)) {
				e.Until = oldEnd
			}
		}
		if p.Until != nil && e.Until == nil {
			e.Until = p.Until
		}
		e.Type = "membership_changed"
		return e, nil
	})
}

func (p Policy) Clip(from, until *time.Time) bool {
	if p.From == nil || (until != nil && !until.After(*p.From)) || (p.Until != nil && !from.Before(*p.Until)) {
		return false
	}
	if from.Before(*p.From) {
		*from = *p.From
	}
	if p.Until != nil && until != nil && until.After(*p.Until) {
		*until = *p.Until
	}
	return true
}

func publish(ctx context.Context, tx *sql.Tx, rows *sql.Rows, scan func(*uuid.UUID) (Event, error)) error {
	defer rows.Close()
	type item struct {
		id uuid.UUID
		e  Event
	}
	var batch []item
	for rows.Next() {
		var id uuid.UUID
		e, err := scan(&id)
		if err != nil {
			return err
		}
		if e.Type != "" {
			batch = append(batch, item{id, e})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range batch {
		if err := appendEvent(ctx, tx, v.id, v.e); err != nil {
			return err
		}
	}
	return nil
}
