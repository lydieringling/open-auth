// Package appstreams is the reference v3 consumer. Each Sync handles one
// independent stream. All instances must use the same business database.
package appstreams

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

//go:embed schema.sql
var Schema string

type Consumer struct {
	DB                                       *sql.DB
	Issuer, Registration, Credential, Stream string
	Client                                   *http.Client
}
type status struct {
	Protocol     string `json:"protocol"`
	Registration string `json:"registration_id"`
	Stream       string `json:"stream"`
	Epoch        string `json:"epoch"`
	Auth         string `json:"authorization_version"`
	Recovery     uint64 `json:"recovery_generation,string"`
	Scope        uint64 `json:"directory_version,string"`
	Ack          uint64 `json:"acked_seq,string"`
	High         uint64 `json:"committed_seq,string"`
	Delivered    uint64 `json:"delivered_seq,string"`
	Ready        bool   `json:"ready"`
	Gap          bool   `json:"gap"`
	Policy       struct {
		Subscribe []string `json:"subscribe"`
	} `json:"policy"`
}
type relationship struct {
	ID string `json:"membership_id"`
}
type event struct {
	Type   string          `json:"type"`
	ID     string          `json:"event_id"`
	Stream string          `json:"stream"`
	Epoch  string          `json:"epoch"`
	Seq    uint64          `json:"seq,string"`
	Sub    string          `json:"sub"`
	Member string          `json:"membership_id"`
	Person string          `json:"person_id"`
	Ranges json.RawMessage `json:"ranges"`
}
type response struct {
	status
	Subjects  []string          `json:"subjects"`
	People    []string          `json:"people"`
	Members   []json.RawMessage `json:"memberships"`
	Profile   json.RawMessage   `json:"profile"`
	Personnel json.RawMessage   `json:"personnel"`
	Next      string            `json:"next"`
	Events    []event           `json:"events"`
}

var ErrUnavailable = errors.New("stream unavailable")
var ErrRebuild = errors.New("stream rebuild required")
var ErrRevoked = errors.New("stream not authorized")

func (c Consumer) owner() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Issuer+"\x00"+c.Registration+"\x00"+c.Stream)))
}
func (s status) matches(t status) bool {
	return s.Auth == t.Auth && s.Epoch == t.Epoch && s.Recovery == t.Recovery && s.Scope == t.Scope
}
func (c Consumer) call(ctx context.Context, action string, s status, body map[string]string) (response, error) {
	var out response
	if !slices.Contains([]string{"platform_profile", "personnel", "membership_history"}, c.Stream) || c.Client == nil {
		return out, ErrUnavailable
	}
	method := "POST"
	var data []byte
	if action == "status" {
		method = "GET"
	} else {
		if body == nil {
			body = map[string]string{}
		}
		body["epoch"] = s.Epoch
		body["authorization_version"] = s.Auth
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.Issuer, "/")+"/v3/application/streams/"+c.Stream+"/"+action, bytes.NewReader(data))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Credential)
	req.Header.Set("Content-Type", "application/json")
	if action == "start" {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	client := *c.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	// A baseline can exceed one server rate window. Keep the writer lock
	// and staging transaction while waiting, subject to the caller deadline.
	if err == nil && res.StatusCode == http.StatusTooManyRequests && action != "status" {
		res.Body.Close()
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(10 * time.Second):
		}
		req.Body, _ = req.GetBody()
		res, err = client.Do(req)
	}
	if err != nil && action == "start" {
		// Lost start: retry the same request and key, never invent another predecessor.
		req.Body, _ = req.GetBody()
		res, err = client.Do(req)
	}
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401:
		return out, ErrUnavailable
	case 403:
		return out, ErrRevoked
	case 404, 409:
		return out, ErrRebuild
	case 200:
	default:
		return out, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil || json.Unmarshal(raw, &out) != nil || out.Protocol != "v3" || out.Stream != c.Stream || out.Registration != c.Registration || out.Ack > out.Delivered || out.Delivered > out.High {
		return out, ErrUnavailable
	}
	var required struct {
		Ready     *bool   `json:"ready"`
		Gap       *bool   `json:"gap"`
		High      *uint64 `json:"committed_seq,string"`
		Delivered *uint64 `json:"delivered_seq,string"`
		Ack       *uint64 `json:"acked_seq,string"`
		Recovery  *uint64 `json:"recovery_generation,string"`
		Scope     *uint64 `json:"directory_version,string"`
		Policy    *struct {
			Subscribe []string `json:"subscribe"`
		} `json:"policy"`
	}
	if json.Unmarshal(raw, &required) != nil || required.Ready == nil || required.Gap == nil ||
		required.High == nil || required.Delivered == nil || required.Ack == nil || required.Recovery == nil ||
		c.Stream == "personnel" && required.Scope == nil || out.Auth == "" || out.Epoch == "" ||
		required.Policy == nil || required.Policy.Subscribe == nil {
		return out, ErrUnavailable
	}
	if !out.Ready || len(out.Policy.Subscribe) == 0 {
		return out, ErrRevoked
	}
	if out.Gap {
		return out, ErrUnavailable
	}
	if action != "status" && action != "start" && !s.matches(out.status) {
		return out, ErrRebuild
	}
	return out, nil
}
func (c Consumer) read(ctx context.Context, s status, key string) (json.RawMessage, error) {
	k := map[string]string{"platform_profile": "sub", "membership_history": "membership_id", "personnel": "person_id"}[c.Stream]
	if key == "" {
		return nil, ErrRebuild
	}
	v, e := c.call(ctx, "read", s, map[string]string{k: key})
	if e != nil {
		return nil, e
	}
	raw := v.Personnel
	if c.Stream == "personnel" {
		var end time.Time
		authorized := s.Policy.Subscribe
		all, valid := parsePersonnelPage(raw, key, authorized, &end)
		if !valid || !slices.Equal(authorized, v.Policy.Subscribe) || v.Next != "" && len(all.History) == 0 {
			return nil, ErrUnavailable
		}
		seen := map[string]bool{}
		for v.Next != "" {
			if seen[v.Next] {
				return nil, ErrRebuild
			}
			seen[v.Next] = true
			v, e = c.call(ctx, "read", s, map[string]string{k: key, "after": v.Next})
			if e != nil {
				return nil, e
			}
			page, valid := parsePersonnelPage(v.Personnel, key, authorized, &end)
			if !valid || len(page.History) == 0 || !slices.Equal(authorized, v.Policy.Subscribe) {
				return nil, ErrUnavailable
			}
			if page.Version != all.Version {
				return nil, ErrRebuild
			}
			all.History = append(all.History, page.History...)
			all.At = page.At
		}
		return json.Marshal(all)
	}
	if c.Stream == "platform_profile" {
		raw = v.Profile
	}
	if c.Stream == "membership_history" {
		if len(v.Members) == 0 {
			return nil, nil
		}
		raw = v.Members[0]
	}
	var obj map[string]json.RawMessage
	var id string
	if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(obj[k], &id) != nil || id != key {
		return nil, ErrRebuild
	}
	return raw, nil
}
func reviewRanges(old, current, event json.RawMessage) (json.RawMessage, error) {
	type span struct {
		From  time.Time `json:"from"`
		Until time.Time `json:"until"`
	}
	var spans []span
	if len(event) > 0 && json.Unmarshal(event, &spans) != nil {
		return nil, ErrRebuild
	}
	for _, raw := range []json.RawMessage{old, current} {
		if len(raw) == 0 {
			continue
		}
		var v struct {
			History []span `json:"history"`
		}
		if json.Unmarshal(raw, &v) != nil {
			return nil, ErrRebuild
		}
		spans = append(spans, v.History...)
	}
	slices.SortFunc(spans, func(a, b span) int { return a.From.Compare(b.From) })
	merged := []span{}
	for _, s := range spans {
		if s.From.IsZero() || !s.From.Before(s.Until) {
			return nil, ErrRebuild
		}
		if n := len(merged); n > 0 && !s.From.After(merged[n-1].Until) {
			if s.Until.After(merged[n-1].Until) {
				merged[n-1].Until = s.Until
			}
		} else {
			merged = append(merged, s)
		}
	}
	return json.Marshal(merged)
}

func (c Consumer) save(ctx context.Context, tx *sql.Tx, s status, key string, v, ranges json.RawMessage, seq uint64) error {
	var e error
	owner := c.owner()
	if c.Stream == "personnel" && seq > 0 {
		// A correction may move or delete an interval. Retain just the
		// affected time ranges of this epoch, never previous field values.
		var old []byte
		e = tx.QueryRowContext(ctx, "SELECT payload FROM open_auth_member_stream_value WHERE owner=? AND object_key=?", owner, key).Scan(&old)
		if e != nil && e != sql.ErrNoRows {
			return e
		}
		ranges, e = reviewRanges(old, v, ranges)
		if e != nil {
			return e
		}
	}
	if v == nil {
		_, e = tx.ExecContext(ctx, "DELETE FROM open_auth_member_stream_value WHERE owner=? AND object_key=?", owner, key)
	} else {
		_, e = tx.ExecContext(ctx, `INSERT INTO open_auth_member_stream_value VALUES(?,?,?) AS v ON DUPLICATE KEY UPDATE payload=v.payload`, owner, key, []byte(v))
	}
	if e != nil || c.Stream == "platform_profile" {
		return e
	}
	// seq 0 is a full recheck against isolated business evidence after rebuild.
	if len(ranges) == 0 {
		ranges = []byte("[]")
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO open_auth_member_stream_review VALUES(?,?,?,?,?)", owner, s.Epoch, seq, key, []byte(ranges))
	return e
}
func (c Consumer) install(ctx context.Context, conn *sql.Conn, old status) (status, error) {
	start, e := c.call(ctx, "start", old, nil)
	if e != nil {
		return status{}, e
	}
	s := start.status
	if s.Epoch == old.Epoch || s.Auth != old.Auth || s.Scope != old.Scope || s.Recovery != old.Recovery ||
		c.Stream == "personnel" && !slices.Equal(s.Policy.Subscribe, old.Policy.Subscribe) {
		return s, ErrRebuild
	}
	tx, e := conn.BeginTx(ctx, nil)
	if e != nil {
		return s, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "DELETE FROM open_auth_member_stream WHERE owner=?", c.owner()); e != nil {
		return s, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO open_auth_member_stream VALUES(?,?,?,?,?,0,NULL,FALSE)", c.owner(), s.Epoch, s.Auth, s.Recovery, s.Scope); e != nil {
		return s, e
	}
	after := ""
	for {
		page, e := c.call(ctx, "page", s, map[string]string{"after": after})
		if e != nil {
			return s, e
		}
		keys := append(page.Subjects, page.People...)
		for _, raw := range page.Members {
			var r relationship
			if json.Unmarshal(raw, &r) != nil {
				return s, ErrRebuild
			}
			keys = append(keys, r.ID)
		}
		for _, k := range keys {
			v, e := c.read(ctx, s, k)
			if e != nil {
				return s, e
			}
			if e = c.save(ctx, tx, s, k, v, nil, 0); e != nil {
				return s, e
			}
		}
		if page.Next == "" {
			break
		}
		if after == page.Next || len(keys) == 0 {
			return s, ErrRebuild
		}
		after = page.Next
	}
	// Staging is committed inactive. A crash here causes a new baseline.
	return s, tx.Commit()
}
func (c Consumer) lock(ctx context.Context) (*sql.Conn, func(), error) {
	conn, err := c.DB.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	owner := c.owner()
	var held int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", owner).Scan(&held); err != nil || held != 1 {
		conn.Close()
		return nil, nil, ErrUnavailable
	}
	return conn, func() {
		defer conn.Close()
		conn.ExecContext(context.Background(), "DO RELEASE_LOCK(?)", owner)
	}, nil
}

func (c Consumer) Sync(ctx context.Context) (err error) {
	conn, release, err := c.lock(ctx)
	if err != nil {
		return err
	}
	defer release()
	owner := c.owner()
	defer func() {
		if errors.Is(err, ErrRevoked) || errors.Is(err, ErrRebuild) {
			clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, e := conn.ExecContext(clean, "DELETE FROM open_auth_member_stream WHERE owner=?", owner)
			err = errors.Join(err, e)
		}
	}()
	remote, err := c.call(ctx, "status", status{}, nil)
	if err != nil {
		return err
	}
	s := remote.status
	var local status
	var seq uint64
	var installed bool
	err = conn.QueryRowContext(ctx, "SELECT epoch,authorization_version,recovery_generation,directory_version,seq,installed FROM open_auth_member_stream WHERE owner=?", owner).Scan(&local.Epoch, &local.Auth, &local.Recovery, &local.Scope, &seq, &installed)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if !installed || !local.matches(s) || seq < s.Ack || seq > s.Delivered {
		if _, err = conn.ExecContext(ctx, "DELETE FROM open_auth_member_stream WHERE owner=?", owner); err != nil {
			return err
		}
		s, err = c.install(ctx, conn, s)
		if err != nil {
			return err
		}
		seq = 0
	}
	if seq > s.Ack {
		if c.Stream == "personnel" {
			if err = validatePendingPersonnel(ctx, conn, owner, s, seq); err != nil {
				return err
			}
		}
		if _, err = c.call(ctx, "ack", s, map[string]string{"ack_seq": fmt.Sprint(seq)}); err != nil {
			return err
		}
	}
	var target uint64
	for first := true; first || seq < target; first = false {
		batch, e := c.call(ctx, "pull", s, nil)
		if e != nil {
			return e
		}
		if first {
			target = batch.High
		}
		if batch.Ack != seq || batch.High < target || len(batch.Events) == 0 && seq < target {
			return ErrRebuild
		}
		if len(batch.Events) == 0 {
			break
		}
		tx, e := conn.BeginTx(ctx, nil)
		if e != nil {
			return e
		}
		e = func() error {
			defer tx.Rollback()
			for _, ev := range batch.Events {
				if ev.Seq != seq+1 || ev.Seq > batch.Delivered || ev.Stream != s.Stream || ev.Epoch != s.Epoch || ev.ID == "" {
					return ErrRebuild
				}
				var k string
				switch c.Stream + "/" + ev.Type {
				case "platform_profile/platform_profile_refresh", "platform_profile/platform_profile_changed":
					k = ev.Sub
				case "membership_history/membership_changed":
					k = ev.Member
				case "personnel/personnel_changed", "personnel/personnel_removed":
					k = ev.Person
				default:
					return ErrRebuild
				}
				if k == "" {
					return ErrRebuild
				}
				var v json.RawMessage
				if ev.Type != "personnel_removed" {
					var e error
					v, e = c.read(ctx, s, k)
					if e != nil {
						return e
					}
				}
				if e := c.save(ctx, tx, s, k, v, ev.Ranges, ev.Seq); e != nil {
					return e
				}
				seq = ev.Seq
			}
			if _, e := tx.ExecContext(ctx, "UPDATE open_auth_member_stream SET seq=? WHERE owner=?", seq, owner); e != nil {
				return e
			}
			return tx.Commit()
		}()
		if e != nil {
			return e
		}
		if _, e = c.call(ctx, "ack", s, map[string]string{"ack_seq": fmt.Sprint(seq)}); e != nil {
			return e
		}
	}
	checked, err := c.call(ctx, "status", s, nil)
	if err != nil {
		return err
	}
	if !s.matches(checked.status) || checked.Ack != seq {
		return ErrRebuild
	}
	_, err = conn.ExecContext(ctx, "UPDATE open_auth_member_stream SET installed=TRUE,fresh_at=UTC_TIMESTAMP(6) WHERE owner=? AND epoch=?", owner, s.Epoch)
	return err
}

// Read rechecks permission and freshness online. Call again before committing
// a business decision and independently check any required directory relations.
func (c Consumer) Read(ctx context.Context, key string) (json.RawMessage, error) {
	// Check and act under the same lock as Sync so revocation also removes
	// staged values and a concurrent install cannot repopulate them.
	conn, release, e := c.lock(ctx)
	if e != nil {
		return nil, e
	}
	defer release()
	owner := c.owner()
	s, e := c.call(ctx, "status", status{}, nil)
	if errors.Is(e, ErrRevoked) {
		clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, purgeErr := conn.ExecContext(clean, "DELETE FROM open_auth_member_stream WHERE owner=?", owner)
		return nil, errors.Join(e, purgeErr)
	}
	if e != nil {
		return nil, e
	}
	if _, e = conn.ExecContext(ctx, `DELETE FROM open_auth_member_stream WHERE owner=? AND
		NOT (epoch=? AND authorization_version=? AND recovery_generation=? AND directory_version=?)`,
		owner, s.Epoch, s.Auth, s.Recovery, s.Scope); e != nil {
		return nil, e
	}
	if s.Ack != s.High {
		return nil, ErrUnavailable
	}
	var v []byte
	e = conn.QueryRowContext(ctx, `SELECT payload FROM open_auth_member_stream JOIN open_auth_member_stream_value USING(owner)
 WHERE owner=? AND installed AND epoch=? AND authorization_version=? AND recovery_generation=? AND directory_version=?
 AND seq=? AND fresh_at>UTC_TIMESTAMP(6)-INTERVAL 5 MINUTE AND object_key=?`, owner, s.Epoch, s.Auth, s.Recovery, s.Scope, s.Ack, key).Scan(&v)
	if e != nil {
		return nil, e
	}
	if c.Stream == "personnel" {
		var end time.Time
		if _, valid := parsePersonnelPage(v, key, s.Policy.Subscribe, &end); !valid {
			// A previous consumer version may have already acknowledged this value.
			// Discard the installation so the next Sync starts a fresh baseline.
			clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, purgeErr := conn.ExecContext(clean, "DELETE FROM open_auth_member_stream WHERE owner=?", owner)
			return nil, errors.Join(ErrRebuild, purgeErr)
		}
	}
	return v, nil
}

// PurgeClosed is an operator-side cleanup for one stream. The separate client
// must authenticate to the configured issuer's management API. The return
// value indicates whether this call removed a local installation or staging row.
func (c Consumer) PurgeClosed(ctx context.Context, management *http.Client) (bool, error) {
	if management == nil || !slices.Contains([]string{"platform_profile", "personnel", "membership_history"}, c.Stream) {
		return false, ErrUnavailable
	}
	id, err := uuid.Parse(c.Registration)
	if err != nil || id.String() != c.Registration {
		return false, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(c.Issuer, "/")+"/v1/management/registrations/"+id.String()+"/delivery", nil)
	if err != nil {
		return false, err
	}
	client := *management
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, ErrUnavailable
	}
	var state struct {
		Registration string `json:"registration_id"`
		State        string `json:"state"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || json.Unmarshal(raw, &state) != nil || state.Registration != c.Registration || state.State != "closed" {
		return false, ErrUnavailable
	}
	conn, release, err := c.lock(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	result, err := conn.ExecContext(ctx, "DELETE FROM open_auth_member_stream WHERE owner=?", c.owner())
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows != 0, err
}
