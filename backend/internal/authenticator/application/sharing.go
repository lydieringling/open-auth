package application

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/entitlement"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

func configureSharing(ctx context.Context, tx *sql.Tx, r registration, in LifecycleInput, op uuid.UUID) error {
	var old []byte
	var grants memberfeed.Grants
	err := tx.QueryRowContext(ctx, `SELECT f.policy,r.sync_display_name,r.sync_employee_number,r.sync_avatar,r.sync_time_zone
 FROM app_registration r LEFT JOIN member_feed f ON f.registration_id=r.id WHERE r.id=?`, r.id[:]).Scan(&old, &grants.Display, &grants.Employee, &grants.Avatar, &grants.Zone)
	if err != nil {
		return err
	}
	var previous memberfeed.Policy
	if len(old) > 0 {
		if err := json.Unmarshal(old, &previous); err != nil {
			return err
		}
	}
	p := previous
	if in.Sharing != nil {
		p = *in.Sharing
	}
	if p.Profile && grants == (memberfeed.Grants{}) {
		if !previous.Profile {
			return authenticator.ErrForbidden
		}
		p.Profile = false
	}
	if len(p.Orgs) > 0 && r.sessionPolicy != authenticator.ManagedSessions {
		return authenticator.ErrSessionPolicyUnsupported
	}
	if len(p.Orgs) > 64 || (len(p.Orgs) == 0 && (p.History || p.From != nil || p.Until != nil)) || (len(p.Orgs) > 0 && p.From == nil) ||
		(p.Until != nil && !p.Until.After(*p.From)) {
		return engine.ErrInput
	}
	for _, bound := range []*time.Time{p.From, p.Until} {
		if bound != nil {
			utc := bound.UTC()
			if utc.Year() < 1000 || utc.Year() > 9999 || utc.Nanosecond()%1000 != 0 {
				return engine.ErrInput
			}
			*bound = utc
		}
	}
	for i, id := range p.Orgs {
		if id == uuid.Nil || slices.Contains(p.Orgs[:i], id) {
			return engine.ErrInput
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM organization WHERE id=?)", id[:]).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return engine.ErrInput
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return err
	}
	before, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	if string(encoded) != string(before) || (p.Profile && grants != r.grants) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM member_feed WHERE registration_id=?", r.id[:]); err != nil {
			return err
		}
		if p.Profile || len(p.Orgs) > 0 {
			if _, err := tx.ExecContext(ctx, "INSERT INTO member_feed(registration_id,policy,epoch) VALUES (?,?,?)", r.id[:], encoded, uuid.Nil[:]); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(safe_details,'$.member_sharing',CAST(? AS JSON),
 '$.sync_display_name',?,'$.sync_employee_number',?,'$.sync_avatar',?,'$.sync_time_zone',?) WHERE operation_id=? AND action='registration_configure'`,
		encoded, grants.Display, grants.Employee, grants.Avatar, grants.Zone, op[:])
	return err
}

type MemberRequest struct {
	Epoch      uuid.UUID `json:"stream_epoch,omitzero"`
	Ack        uint64    `json:"ack_seq,string"`
	After      string    `json:"after"`
	Membership uuid.UUID `json:"membership_id,omitzero"`
	Limit      int       `json:"limit"`
}

type MemberRecord struct {
	ID      uuid.UUID  `json:"membership_id"`
	Person  uuid.UUID  `json:"person_id"`
	Org     uuid.UUID  `json:"org_id"`
	Start   time.Time  `json:"valid_from"`
	End     *time.Time `json:"valid_until,omitempty"`
	Version uint64     `json:"version,string"`
}

type MemberPage struct {
	Epoch    uuid.UUID          `json:"stream_epoch"`
	Policy   memberfeed.Policy  `json:"member_sharing"`
	Ack      uint64             `json:"acked_seq,string"`
	High     uint64             `json:"committed_seq,string"`
	Next     string             `json:"next,omitempty"`
	Subjects []string           `json:"subjects,omitempty"`
	History  []MemberRecord     `json:"memberships,omitempty"`
	Events   []memberfeed.Event `json:"events,omitempty"`
}

func (p *Service) Members(ctx context.Context, raw, action string, in MemberRequest) (MemberPage, error) {
	if action == "start" && in != (MemberRequest{}) {
		return MemberPage{}, engine.ErrInput
	}
	if in.Limit == 0 {
		in.Limit = 50
	}
	if in.Limit < 1 || in.Limit > 100 || len(in.After) > 255 {
		return MemberPage{}, engine.ErrInput
	}
	return applicationCall(ctx, p, raw, "member_"+action, func(tx *sql.Tx, r registration) (MemberPage, error) {
		var out MemberPage
		if r.state != "active" {
			return out, authenticator.ErrForbidden
		}
		if action == "start" {
			if err := memberfeed.Barrier(ctx, tx, true); err != nil {
				return out, err
			}
		}
		var recovery, stored, delivered uint64
		var policy []byte
		err := tx.QueryRowContext(ctx, `SELECT f.policy,f.epoch,f.recovery_generation,c.generation,f.high_seq,f.delivered_seq,f.ack_seq
 FROM member_feed f JOIN recovery_state c ON c.singleton=1
 JOIN oidc_client o ON o.registration_id=f.registration_id AND o.enabled WHERE f.registration_id=? FOR UPDATE OF f FOR SHARE OF c`, r.id[:]).
			Scan(&policy, &out.Epoch, &stored, &recovery, &out.High, &delivered, &out.Ack)
		if err == sql.ErrNoRows {
			return out, authenticator.ErrForbidden
		}
		if err != nil {
			return out, err
		}
		if err = json.Unmarshal(policy, &out.Policy); err != nil {
			return out, err
		}
		if r.sessionPolicy != authenticator.ManagedSessions && len(out.Policy.Orgs) > 0 {
			return out, authenticator.ErrForbidden
		}
		standalone := action == "history" && in.Epoch == uuid.Nil
		if !standalone && !out.Policy.Profile && !out.Policy.History {
			return out, authenticator.ErrForbidden
		}
		if action != "start" && !standalone {
			if in.Epoch == uuid.Nil || out.Epoch != in.Epoch {
				return out, authenticator.ErrStaleEpoch
			}
			if stored != recovery {
				return out, authenticator.ErrReconcile
			}
			if out.Ack < out.High {
				var expired bool
				err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM member_feed_event WHERE registration_id=? AND seq=? AND created_at>UTC_TIMESTAMP(6)-INTERVAL 7 DAY)`, r.id[:], out.Ack+1).Scan(&expired)
				if err != nil {
					return out, err
				}
				if expired {
					return out, authenticator.ErrReconcile
				}
			}
		}
		switch action {
		case "start":
			out.Epoch = uuid.New()
			out.Ack, out.High = 0, 0
			err = memberfeed.Reset(ctx, tx, r.id, out.Epoch, recovery)
		case "subjects":
			if !out.Policy.Profile {
				return out, authenticator.ErrForbidden
			}
			err = out.subjects(ctx, tx, r, in)
		case "history":
			if len(out.Policy.Orgs) == 0 {
				return out, authenticator.ErrForbidden
			}
			err = out.history(ctx, tx, r, in)
		case "pull":
			err = out.pull(ctx, tx, r, in)
		case "ack":
			if in.Ack == 0 || in.Ack > delivered {
				return out, engine.ErrInput
			}
			if in.Ack > out.Ack {
				out.Ack = in.Ack
				if _, err = tx.ExecContext(ctx, "DELETE FROM member_feed_event WHERE registration_id=? AND seq<=?", r.id[:], in.Ack); err == nil {
					_, err = tx.ExecContext(ctx, "UPDATE member_feed SET ack_seq=? WHERE registration_id=?", in.Ack, r.id[:])
				}
			}
		default:
			return out, engine.ErrInput
		}
		if err != nil {
			return out, err
		}
		return out, dbx.AuditRead(ctx, tx, uuid.Nil, uuid.Nil, uuid.Nil, r.id, "member_"+action)
	})
}

// Use the same authorized projection for baseline paging and delivery.
// One query per page avoids repeated recursive grant lookups under the registration lock.
func sharedSubjects(ctx context.Context, tx *sql.Tx, r registration, after string, limit int, only []string) ([]string, error) {
	query := entitlement.EffectiveSources + ` SELECT sub.external_subject FROM app_subject sub JOIN account a ON a.id=sub.account_id
 JOIN organization o ON o.id=? WHERE sub.registration_id=? AND sub.first_admitted_at IS NOT NULL AND sub.external_subject>?
 AND a.state='active' AND NOT a.frozen AND o.state='active' AND ` + entitlement.EligibilityPredicate
	args := []any{r.id[:], r.base[:], r.id[:], after}
	if only != nil {
		ids, err := json.Marshal(only)
		if err != nil {
			return nil, err
		}
		query += ` AND sub.external_subject IN (SELECT id FROM JSON_TABLE(?, '$[*]' COLUMNS(id VARCHAR(255) PATH '$')) ids)`
		args = append(args, ids)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY sub.external_subject LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			return nil, err
		}
		result = append(result, sub)
	}
	return result, rows.Err()
}

func (out *MemberPage) subjects(ctx context.Context, tx *sql.Tx, r registration, in MemberRequest) error {
	subjects, err := sharedSubjects(ctx, tx, r, in.After, in.Limit+1, nil)
	if err != nil {
		return err
	}
	if len(subjects) > in.Limit {
		subjects = subjects[:in.Limit]
		out.Next = subjects[in.Limit-1]
	}
	out.Subjects = subjects
	return nil
}

func (out *MemberPage) history(ctx context.Context, tx *sql.Tx, r registration, in MemberRequest) error {
	var after uuid.UUID
	var err error
	if in.After != "" {
		if after, err = uuid.Parse(in.After); err != nil {
			return engine.ErrInput
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.account_id,m.org_id,m.started_at,m.ended_at,
 (SELECT MAX(v.version) FROM membership_revision v WHERE v.membership_id=m.id)
 FROM member_feed f JOIN JSON_TABLE(f.policy,'$.history_org_ids[*]' COLUMNS(org CHAR(36) PATH '$')) ids
 JOIN membership m ON m.org_id=UUID_TO_BIN(ids.org)
 WHERE f.registration_id=? AND m.id>? AND (? IS NULL OR m.id=?) AND (m.ended_at IS NULL OR m.ended_at>?)
 AND (? IS NULL OR m.started_at<?) ORDER BY m.id LIMIT ?`, r.id[:], after[:], dbx.NullableID(in.Membership), in.Membership[:], out.Policy.From, out.Policy.Until, out.Policy.Until, in.Limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.History) == in.Limit {
			out.Next = out.History[in.Limit-1].ID.String()
			break
		}
		var m MemberRecord
		if err := rows.Scan(&m.ID, &m.Person, &m.Org, &m.Start, &m.End, &m.Version); err != nil {
			return err
		}
		if !out.Policy.Clip(&m.Start, m.End) {
			return authenticator.ErrReconcile
		}
		if m.End == nil {
			m.End = out.Policy.Until
		}
		out.History = append(out.History, m)
	}
	return rows.Err()
}

func (out *MemberPage) pull(ctx context.Context, tx *sql.Tx, r registration, in MemberRequest) error {
	rows, err := tx.QueryContext(ctx, "SELECT payload FROM member_feed_event WHERE registration_id=? AND seq>? ORDER BY seq LIMIT ?", r.id[:], out.Ack, in.Limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	last := out.Ack
	for rows.Next() {
		var data []byte
		var e memberfeed.Event
		if err := rows.Scan(&data); err != nil {
			return err
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		last++
		if e.Sequence != last {
			return authenticator.ErrReconcile
		}
		out.Events = append(out.Events, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if last != min(out.High, out.Ack+uint64(in.Limit)) {
		return authenticator.ErrReconcile
	}
	var candidates, allowed []string
	for _, e := range out.Events {
		if e.Subject != "" {
			candidates = append(candidates, e.Subject)
		}
	}
	if len(candidates) > 0 {
		allowed, err = sharedSubjects(ctx, tx, r, "", len(candidates), candidates)
		if err != nil {
			return err
		}
	}
	for i, e := range out.Events {
		switch e.Type {
		case "profile_changed", "profile_refresh":
			if !out.Policy.Profile {
				return authenticator.ErrReconcile
			}
			fields := r.grants.Filter(e.Fields)
			if !slices.Contains(allowed, e.Subject) || (e.Type == "profile_changed" && len(fields) == 0) {
				out.Events[i] = memberfeed.Event{Sequence: e.Sequence, Type: "watermark"}
			} else {
				out.Events[i].Fields = fields
			}
		case "membership_changed":
			if !out.Policy.History || !slices.Contains(out.Policy.Orgs, e.Org) || e.From == nil || !out.Policy.Clip(e.From, e.Until) {
				return authenticator.ErrReconcile
			}
			if e.Until == nil {
				out.Events[i].Until = out.Policy.Until
			}
		default:
			return authenticator.ErrReconcile
		}
	}
	if last == out.Ack {
		return nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE member_feed SET delivered_seq=GREATEST(delivered_seq,?) WHERE registration_id=?", last, r.id[:])
	return err
}
