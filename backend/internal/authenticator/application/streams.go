package application

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"github.com/google/uuid"
	"net/http"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
	"slices"
	"time"
)

type StreamInput struct {
	Epoch         uuid.UUID           `json:"epoch,omitzero"`
	Authorization uuid.UUID           `json:"authorization_version,omitzero"`
	Ack           uint64              `json:"ack_seq,string"`
	After         string              `json:"after"`
	Limit         int                 `json:"limit"`
	Person        uuid.UUID           `json:"person_id,omitzero"`
	Membership    uuid.UUID           `json:"membership_id,omitzero"`
	Subject       string              `json:"sub,omitempty"`
	AsOf          *time.Time          `json:"as_of,omitempty"`
	Window        *personnel.Interval `json:"window,omitempty"`
}
type Membership struct {
	ID     uuid.UUID `json:"membership_id"`
	Person uuid.UUID `json:"person_id"`
	Org    uuid.UUID `json:"org_id"`
	personnel.Interval
}
type StreamResult struct {
	Protocol      string                             `json:"protocol"`
	Registration  uuid.UUID                          `json:"registration_id"`
	Stream        string                             `json:"stream"`
	Policy        memberfeed.Policy                  `json:"policy"`
	Epoch         uuid.UUID                          `json:"epoch"`
	Authorization uuid.UUID                          `json:"authorization_version"`
	Recovery      uint64                             `json:"recovery_generation,string"`
	Ack           uint64                             `json:"acked_seq,string"`
	High          uint64                             `json:"committed_seq,string"`
	Delivered     uint64                             `json:"delivered_seq,string"`
	Scope         uint64                             `json:"directory_version,string,omitzero"`
	Ready         bool                               `json:"ready"`
	Gap           bool                               `json:"gap"`
	Zone          string                             `json:"time_zone,omitempty"`
	Next          string                             `json:"next,omitempty"`
	Coverage      map[uuid.UUID][]personnel.Interval `json:"coverage,omitempty"`
	People        []uuid.UUID                        `json:"people,omitempty"`
	Subjects      []string                           `json:"subjects,omitempty"`
	Memberships   []Membership                       `json:"memberships,omitempty"`
	Profile       *KnownSubject                      `json:"profile,omitempty"`
	Personnel     *memberfeed.Projection             `json:"personnel,omitempty"`
	Events        []memberfeed.Event                 `json:"events,omitempty"`
}

func (p *Service) LimitStream(ctx context.Context, raw, s string, status bool) error {
	if !slices.Contains(memberfeed.Streams, s) {
		return engine.ErrInput
	}
	if status {
		s = "status-" + s
	}
	return p.limit(ctx, raw, "stream-"+s, 240)
}
func (p *Service) Stream(ctx context.Context, raw, s, action, key string, in StreamInput) (StreamResult, error) {
	if !slices.Contains(memberfeed.Streams, s) || in.Limit < 0 || in.Limit > 100 || len(in.After) > 1024 || in.AsOf != nil && in.Window != nil || in.Window != nil && !in.Window.Valid() {
		return StreamResult{}, engine.ErrInput
	}
	object := in.Person != uuid.Nil || in.Subject != "" || in.Membership != uuid.Nil || in.AsOf != nil || in.Window != nil
	paged := action == "page" || action == "read" && s == memberfeed.HRStream && in.AsOf == nil
	if action != "read" && object || action != "ack" && in.Ack != 0 || !paged && (in.After != "" || action != "pull" && in.Limit != 0) {
		return StreamResult{}, engine.ErrInput
	}
	if in.Limit == 0 {
		in.Limit = 50
	}
	auditAction := "stream_" + s + "_" + action
	if dbx.RequestID(ctx) == uuid.Nil {
		ctx = dbx.WithRequestID(ctx, uuid.New())
	}
	audit := dbx.RequestAudit(ctx)
	audit.Action, audit.Subject = auditAction, in.Person
	meta := map[string]any{"stream": s, "membership_id": in.Membership, "sub": in.Subject, "items": 0}
	audit.SafeDetails = meta
	var avatar, account uuid.UUID
	result, err := applicationCall(ctx, p, raw, auditAction, func(tx *sql.Tx, r registration) (StreamResult, error) {
		out := StreamResult{Protocol: "v3", Registration: r.id, Stream: s}
		var stored uint64
		var enabled bool
		if err := tx.QueryRowContext(ctx, "SELECT generation,EXISTS(SELECT 1 FROM oidc_client WHERE registration_id=? AND enabled) FROM recovery_state WHERE singleton=1 FOR SHARE", r.id[:]).Scan(&out.Recovery, &enabled); err != nil {
			return out, err
		}
		out.Ready = r.state == "active" && enabled
		if s == memberfeed.HRStream {
			out.Zone = "Asia/Shanghai"
			var mirror bool
			err := tx.QueryRowContext(ctx, `SELECT scope_version,ready AND recovery_generation=? AND permission='mirror' AND mapping_mode='complete' FROM app_directory WHERE registration_id=?`, out.Recovery, r.id[:]).Scan(&out.Scope, &mirror)
			if err != nil {
				return out, err
			}
			out.Ready = out.Ready && mirror
		}
		if action == "start" {
			if err := memberfeed.Barrier(ctx, tx, true); err != nil {
				return out, err
			}
		}
		var data []byte
		var start sql.NullString
		var previous uuid.UUID
		err := tx.QueryRowContext(ctx, `SELECT p.policy,p.authorization,f.epoch,f.recovery_generation,f.high_seq,f.delivered_seq,f.ack_seq,f.start_key,f.previous_epoch
 FROM stream_policy p JOIN stream_progress f USING(registration_id,stream) WHERE p.registration_id=? AND p.stream=? FOR UPDATE OF f`, r.id[:], s).Scan(&data, &out.Authorization, &out.Epoch, &stored, &out.High, &out.Delivered, &out.Ack, &start, &previous)
		if err == sql.ErrNoRows {
			err = nil
			out.Ready = false
		} else if err != nil {
			return out, err
		} else if err = json.Unmarshal(data, &out.Policy); err != nil {
			return out, err
		}
		online := action == "read" && in.Epoch == uuid.Nil
		fields := out.Policy.Subscribe
		if online {
			fields = out.Policy.Read
		}
		meta["fields"] = fields
		meta["authorization"] = out.Authorization
		meta["epoch"] = out.Epoch
		meta["directory_version"] = out.Scope
		meta["range_policy"] = streamPolicyScope(out.Policy)
		expiredPolicy := out.Policy.Expires != nil && !r.now.Before(*out.Policy.Expires)
		if s != memberfeed.ProfileStream && r.sessionPolicy != authenticator.ManagedSessions || expiredPolicy {
			out.Ready = false
		}
		if !out.Ready {
			if expiredPolicy && action == "status" {
				if err = expireSharing(ctx, tx, r.id, r.base, out.Authorization, out.Policy); err != nil {
					return out, err
				}
				out.Authorization, out.Epoch, out.High, out.Delivered, out.Ack = uuid.Nil, uuid.Nil, 0, 0, 0
			}
			out.Policy = memberfeed.Policy{}
			if action != "status" {
				return out, authenticator.ErrForbidden
			}
		}
		if s == memberfeed.HRStream && out.Ready {
			out.Gap, err = memberfeed.Due(ctx, tx, r.id, r.base, out.Policy)
			if err != nil {
				return out, err
			}
			if out.Gap && action != "status" {
				return out, authenticator.ErrReconcile
			}
		}
		if action != "status" && !online {
			if len(out.Policy.Subscribe) == 0 {
				return out, authenticator.ErrForbidden
			}
			if in.Authorization != out.Authorization {
				return out, authenticator.ErrStaleEpoch
			}
			if action != "start" {
				if in.Epoch == uuid.Nil || in.Epoch != out.Epoch {
					return out, authenticator.ErrStaleEpoch
				}
				if stored != out.Recovery || out.High-out.Ack >= memberfeed.MaxBacklog {
					return out, authenticator.ErrReconcile
				}
				if out.Ack < out.High {
					var expired bool
					if err = tx.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM stream_event WHERE registration_id=? AND stream=? AND epoch=? AND seq=? AND created_at>UTC_TIMESTAMP(6)-INTERVAL 7 DAY)", r.id[:], s, out.Epoch[:], out.Ack+1).Scan(&expired); err != nil {
						return out, err
					}
					if expired {
						return out, authenticator.ErrReconcile
					}
				}
			}
		} else if online && in.Authorization != uuid.Nil {
			return out, engine.ErrInput
		}
		switch action {
		case "status":
		case "start":
			if !operation.ValidKey(key) {
				return out, engine.ErrInput
			}
			if start.Valid && start.String == key {
				if previous != in.Epoch || stored != out.Recovery {
					return out, authenticator.ErrIdempotency
				}
				break
			}
			if in.Epoch != out.Epoch {
				return out, authenticator.ErrStaleEpoch
			}
			out.Epoch = uuid.New()
			out.High = 0
			out.Delivered = 0
			out.Ack = 0
			if err = memberfeed.Reset(ctx, tx, r.id, s, out.Epoch, out.Recovery); err != nil {
				return out, err
			}
			if s == memberfeed.HRStream {
				if err = memberfeed.Seed(ctx, tx, r.id, out.Authorization, out.Policy); err != nil {
					return out, err
				}
			}
			_, err = tx.ExecContext(ctx, "UPDATE stream_progress SET start_key=?,previous_epoch=? WHERE registration_id=? AND stream=?", key, in.Epoch[:], r.id[:], s)
		case "page":
			err = p.streamPage(ctx, tx, r, &out, in)
		case "read":
			switch s {
			case memberfeed.ProfileStream:
				if in.Subject == "" || in.Person != uuid.Nil || in.Membership != uuid.Nil || in.AsOf != nil || in.Window != nil {
					return out, engine.ErrInput
				}
				v, e := knownSubject(ctx, tx, r, in.Subject)
				if e != nil {
					return out, e
				}
				if !v.Eligible {
					return out, authenticator.ErrMissing
				}
				if !slices.Contains(fields, "display_name") {
					v.DisplayName = ""
				}
				if !slices.Contains(fields, "time_zone") {
					v.TimeZone = ""
				}
				if slices.Contains(fields, "avatar") {
					avatar, account = v.avatar, v.account
				}
				out.Profile = &v.KnownSubject
			case memberfeed.HistoryStream:
				if in.Membership == uuid.Nil || in.Person != uuid.Nil || in.Subject != "" || in.Window != nil || in.AsOf != nil {
					return out, engine.ErrInput
				}
				err = out.history(ctx, tx, in.Membership, uuid.Nil, 1)
			case memberfeed.HRStream:
				if in.Person == uuid.Nil || in.Subject != "" || in.Window != nil && (in.Window.Until == nil || in.Window.Until.After(r.now)) {
					return out, engine.ErrInput
				}
				v, e := memberfeed.Project(ctx, tx, r.id, out.Authorization, in.Person, in.Membership, out.Policy, !online, in.AsOf, in.Window)
				if e != nil {
					return out, e
				}
				if e = p.historyPage(r, &out, in, &v); e != nil {
					return out, e
				}
				out.Personnel = &v
				if !online && in.Membership == uuid.Nil && in.AsOf == nil && in.Window == nil {
					err = memberfeed.Track(ctx, tx, r.id, v, true)
				}
			}
		case "pull":
			err = out.pull(ctx, tx, r, in.Limit)
		case "ack":
			if in.Ack == 0 || in.Ack > out.Delivered {
				return out, engine.ErrInput
			}
			if in.Ack > out.Ack {
				out.Ack = in.Ack
				if _, err = tx.ExecContext(ctx, "DELETE FROM stream_event WHERE registration_id=? AND stream=? AND epoch=? AND seq<=?", r.id[:], s, out.Epoch[:], out.Ack); err == nil {
					_, err = tx.ExecContext(ctx, "UPDATE stream_progress SET ack_seq=? WHERE registration_id=? AND stream=?", out.Ack, r.id[:], s)
				}
			}
		default:
			return out, engine.ErrInput
		}
		if err != nil {
			return out, err
		}
		meta["epoch"], meta["acked_seq"] = out.Epoch, out.Ack
		items := len(out.People) + len(out.Subjects) + len(out.Memberships) + len(out.Events)
		if out.Profile != nil || out.Personnel != nil {
			items++
		}
		if avatar != uuid.Nil {
			return out, nil
		}
		meta["items"] = items
		return out, dbx.AuditReadDetails(ctx, tx, uuid.Nil, r.base, in.Person, r.id, auditAction, meta)
	})
	if err == nil && avatar != uuid.Nil {
		result.Profile.AvatarThumbnail = p.profiles.AvatarThumbnails(ctx, map[uuid.UUID]uuid.UUID{account: avatar})[account]
		if len(result.Profile.AvatarThumbnail) == 0 {
			return StreamResult{}, p.auditApplicationError(ctx, result.Registration, auditAction, errors.New("thumbnail unavailable"))
		}
		meta["items"] = 1
		if err = dbx.AuditResponse(ctx, p.db, auditAction, http.StatusOK, "OK"); err != nil {
			return StreamResult{}, err
		}
	}
	return result, err
}

// The cursor pins both the visible projection and the query. Never splice
// history from different revisions, even across an online grant change.
func (p *Service) historyPage(r registration, out *StreamResult, in StreamInput, v *memberfeed.Projection) error {
	after := in.After
	in.After = ""
	scope := memberfeed.Hash([]any{"personnel_history", out.Registration, in})
	cursor := struct {
		Offset              int
		Expiry              int64
		Version             string
		Auth                uuid.UUID
		Recovery, Directory uint64
	}{0, r.now.Add(15 * time.Minute).Unix(), v.Version, out.Authorization, out.Recovery, out.Scope}
	if after != "" {
		b, e := base64.RawURLEncoding.DecodeString(after)
		if e != nil {
			return engine.ErrInput
		}
		raw, e := p.cipher.Open(scope, b)
		if e != nil || json.Unmarshal([]byte(raw), &cursor) != nil {
			return engine.ErrInput
		}
		if cursor.Expiry <= r.now.Unix() || cursor.Version != v.Version || cursor.Auth != out.Authorization || cursor.Recovery != out.Recovery || cursor.Directory != out.Scope || cursor.Offset <= 0 || cursor.Offset >= len(v.History) {
			return authenticator.ErrStaleEpoch
		}
	}
	end := min(cursor.Offset+in.Limit, len(v.History))
	if end < len(v.History) {
		next := cursor
		next.Offset = end
		data, e := json.Marshal(next)
		if e != nil {
			return e
		}
		b, e := p.cipher.Seal(scope, string(data))
		if e != nil {
			return e
		}
		out.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	v.History = v.History[cursor.Offset:end]
	return nil
}
func (p *Service) streamPage(ctx context.Context, tx *sql.Tx, r registration, out *StreamResult, in StreamInput) error {
	scope := memberfeed.Hash([]any{out.Registration, out.Stream, out.Epoch, out.Authorization, in.Limit})
	anchor := struct {
		Key    string
		Expiry int64
	}{Expiry: r.now.Add(15 * time.Minute).Unix()}
	if in.After != "" {
		b, e := base64.RawURLEncoding.DecodeString(in.After)
		if e != nil {
			return engine.ErrInput
		}
		v, e := p.cipher.Open(scope, b)
		if e != nil || json.Unmarshal([]byte(v), &anchor) != nil || anchor.Expiry <= r.now.Unix() {
			return engine.ErrInput
		}
	}
	var id uuid.UUID
	var e error
	if anchor.Key != "" && out.Stream != memberfeed.ProfileStream {
		id, e = uuid.Parse(anchor.Key)
		if e != nil {
			return engine.ErrInput
		}
	}
	n := in.Limit
	anchorKey := anchor.Key
	anchor.Key = ""
	switch out.Stream {
	case memberfeed.ProfileStream:
		out.Subjects, e = sharedSubjects(ctx, tx, r, anchorKey, n+1, nil)
		if len(out.Subjects) > n {
			out.Subjects = out.Subjects[:n]
			anchor.Key = out.Subjects[n-1]
		}
	case memberfeed.HistoryStream:
		e = out.history(ctx, tx, uuid.Nil, id, n+1)
		if len(out.Memberships) > n {
			out.Memberships = out.Memberships[:n]
			anchor.Key = out.Memberships[n-1].ID.String()
		}
	case memberfeed.HRStream:
		projectPolicy, err := memberfeed.ResolvePersonnelOrganizations(ctx, tx, out.Policy)
		if err != nil {
			return err
		}
		out.People, e = memberfeed.People(ctx, tx, r.id, projectPolicy, id, n+1)
		if len(out.People) > n {
			out.People = out.People[:n]
			anchor.Key = out.People[n-1].String()
		}
		for _, person := range out.People {
			v, err := memberfeed.Project(ctx, tx, r.id, out.Authorization, person, uuid.Nil, projectPolicy, true, nil, nil)
			if err != nil {
				return err
			}
			if len(v.History) > 0 {
				if out.Coverage == nil {
					out.Coverage = make(map[uuid.UUID][]personnel.Interval)
				}
				for _, seg := range v.History {
					spans := out.Coverage[person]
					if n := len(spans); n > 0 && spans[n-1].Until.Equal(seg.From) {
						spans[n-1].Until = seg.Until
					} else {
						spans = append(spans, seg.Interval)
					}
					out.Coverage[person] = spans
				}
			}
			if err = memberfeed.Track(ctx, tx, r.id, v, true); err != nil {
				return err
			}
		}
	}
	if e != nil || anchor.Key == "" {
		return e
	}
	data, e := json.Marshal(anchor)
	if e != nil {
		return e
	}
	b, e := p.cipher.Seal(scope, string(data))
	out.Next = base64.RawURLEncoding.EncodeToString(b)
	return e
}
func (out *StreamResult) history(ctx context.Context, tx *sql.Tx, only, after uuid.UUID, limit int) error {
	p := out.Policy
	ids, e := memberfeed.HistoryOrganizations(ctx, tx, p)
	if e != nil {
		return e
	}
	raw, e := json.Marshal(ids)
	if e != nil {
		return e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,account_id,org_id,started_at,ended_at FROM membership WHERE JSON_CONTAINS(?,JSON_QUOTE(BIN_TO_UUID(org_id)))
 AND id>? AND (? IS NULL OR id=?) AND (ended_at IS NULL OR ended_at>?) AND (? IS NULL OR started_at<?) ORDER BY id LIMIT ?`, raw, after[:], dbx.NullableID(only), only[:], p.From, p.Until, p.Until, limit)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var m Membership
		if e = rows.Scan(&m.ID, &m.Person, &m.Org, &m.From, &m.Until); e != nil {
			return e
		}
		if x, ok := p.Clip(m.Interval); ok {
			m.Interval = x
			out.Memberships = append(out.Memberships, m)
		}
	}
	return rows.Err()
}
func (out *StreamResult) pull(ctx context.Context, tx *sql.Tx, r registration, n int) error {
	rows, e := tx.QueryContext(ctx, "SELECT payload FROM stream_event WHERE registration_id=? AND stream=? AND epoch=? AND seq>? ORDER BY seq LIMIT ?", r.id[:], out.Stream, out.Epoch[:], out.Ack, n)
	if e != nil {
		return e
	}
	defer rows.Close()
	last := out.Ack
	var subs []string
	for rows.Next() {
		var raw []byte
		var event memberfeed.Event
		if e = rows.Scan(&raw); e != nil {
			return e
		}
		last++
		if json.Unmarshal(raw, &event) != nil || event.Sequence != last || event.Stream != out.Stream || event.Epoch != out.Epoch {
			return authenticator.ErrReconcile
		}
		out.Events = append(out.Events, event)
		if event.Subject != "" && !slices.Contains(subs, event.Subject) {
			subs = append(subs, event.Subject)
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if last != min(out.High, out.Ack+uint64(n)) {
		return authenticator.ErrReconcile
	}
	if len(subs) > 0 {
		allowed, e := sharedSubjects(ctx, tx, r, "", len(subs), subs)
		if e != nil {
			return e
		}
		if len(allowed) != len(subs) {
			return authenticator.ErrReconcile
		}
	}
	for _, v := range out.Events {
		if v.Type == "personnel_changed" {
			current, e := memberfeed.Project(ctx, tx, r.id, out.Authorization, v.Person, uuid.Nil, out.Policy, true, nil, nil)
			if e == authenticator.ErrMissing {
				return authenticator.ErrReconcile
			}
			if e != nil {
				return e
			}
			if e = memberfeed.Track(ctx, tx, r.id, current, true); e != nil {
				return e
			}
		}
	}
	if last > out.Delivered {
		out.Delivered = last
		_, e = tx.ExecContext(ctx, "UPDATE stream_progress SET delivered_seq=? WHERE registration_id=? AND stream=?", last, r.id[:], out.Stream)
	}
	return e
}
