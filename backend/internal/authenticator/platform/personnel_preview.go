package platform

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/engine"
	"reflect"
	"slices"
	"strings"
	"time"
)

type HRContext struct {
	Base  uuid.UUID `json:"base_id"`
	Grant uuid.UUID `json:"grant_id,omitzero"`
	Org   uuid.UUID `json:"org_id,omitzero"`
	Duty  uuid.UUID `json:"duty_id,omitzero"`
}
type Proposal struct {
	HRContext
	ID        uuid.UUID          `json:"request_id"`
	Person    uuid.UUID          `json:"person_id"`
	Version   uint64             `json:"expected_version,string"`
	Changes   personnel.Timeline `json:"changes"`
	Effective time.Time          `json:"effective_at"`
	Reason    string             `json:"reason"`
	Basis     string             `json:"basis"`
	Files     []uuid.UUID        `json:"files,omitempty"`
	Candidate uuid.UUID          `json:"candidate_id,omitzero"`
	Exclude   bool               `json:"exclude,omitzero"`
	Cancel    uuid.UUID          `json:"cancel_id,omitzero"`
	Preview   string             `json:"preview,omitempty"`
}
type PreviewWarning struct {
	Code   string    `json:"code"`
	Object uuid.UUID `json:"object_id,omitzero"`
	Kind   string    `json:"kind,omitempty"`
	org    uuid.UUID
}

type Preview struct {
	Conflict string             `json:"conflict,omitempty"`
	Warnings []PreviewWarning   `json:"warnings,omitempty"`
	Before   personnel.Timeline `json:"before"`
	After    personnel.Timeline `json:"after"`
	Required []string           `json:"required"`
	Token    string             `json:"preview"`
	facts    personnel.Timeline
	version  uint64
}

func (in Proposal) changedKinds() []string {
	var fields []string
	for _, f := range in.Changes {
		if !slices.Contains(fields, f.Kind) {
			fields = append(fields, f.Kind)
		}
	}
	return fields
}

func (in Proposal) required() []string {
	fields := in.changedKinds()
	if len(in.Files) > 0 {
		fields = append(fields, "files")
	}
	return fields
}
func (in Proposal) authorized(ctx context.Context, tx *sql.Tx, who, grant uuid.UUID, review bool) error {
	if who == in.Person {
		return authenticator.ErrForbidden
	}
	if !review && in.Duty != uuid.Nil {
		if grant != uuid.Nil || len(in.Files) > 0 || in.Candidate != uuid.Nil || in.Cancel != uuid.Nil || len(in.Changes) == 0 {
			return authenticator.ErrForbidden
		}
		duty, e := organization.ActiveDuty(ctx, tx, who, in.Org)
		if e != nil {
			return e
		}
		if duty != in.Duty {
			return authenticator.ErrForbidden
		}
		for _, f := range in.Changes {
			if f.Kind != "position" || f.Org != in.Org || f.Void {
				return authenticator.ErrForbidden
			}
			var live bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM membership WHERE id=? AND org_id=? AND account_id=? AND live_slot=1 AND started_at<=UTC_TIMESTAMP(6))", f.Membership[:], f.Org[:], in.Person[:]).Scan(&live); err != nil {
				return err
			}
			if !live {
				return authenticator.ErrForbidden
			}
		}
		return nil
	}
	g, e := hrGrant(ctx, tx, grant, who, in.Base)
	if e != nil {
		return e
	}
	return in.authorizedGrant(ctx, tx, g, review)
}

func (in Proposal) authorizedGrant(ctx context.Context, tx *sql.Tx, g HRGrant, review bool) error {
	if g.Scope.Org != uuid.Nil && (in.Candidate != uuid.Nil || in.Exclude) {
		return authenticator.ErrForbidden
	}
	if (review && g.Role == "editor") || (!review && g.Role != "editor") || !includes(g.Scope.Fields, in.required()) {
		return authenticator.ErrForbidden
	}
	for _, f := range in.Changes {
		if !g.covers(ctx, tx, f.Org) {
			return authenticator.ErrForbidden
		}
	}
	return nil
}

func inScope(t personnel.Timeline, in Proposal) personnel.Timeline {
	out := personnel.Timeline{}
	for _, f := range t {
		for _, c := range in.Changes {
			if c.Kind == f.Kind && c.ID == f.ID && (c.Kind != "position" || c.Membership == f.Membership && c.Org == f.Org) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}
func checkPosition(ctx context.Context, tx *sql.Tx, in Proposal, f *personnel.Fact, old personnel.Fact) error {
	var rel personnel.Interval
	if f.PositionNone {
		err := tx.QueryRowContext(ctx, "SELECT started_at,ended_at FROM membership WHERE id=? AND org_id=? AND account_id=?",
			f.Membership[:], f.Org[:], in.Person[:]).Scan(&rel.From, &rel.Until)
		if err == sql.ErrNoRows || err == nil && !rel.Contains(f.Span()) {
			return authenticator.ErrConflict
		}
		return err
	}
	var version uint64
	var name, code string
	var enabled bool
	err := tx.QueryRowContext(ctx, `SELECT m.started_at,m.ended_at,e.name,e.code,e.version,e.enabled FROM membership m JOIN position_entry e ON e.base_id=?
 WHERE m.id=? AND m.org_id=? AND m.account_id=? AND e.id=?`, in.Base[:], f.Membership[:], f.Org[:], in.Person[:], f.Position[:]).Scan(&rel.From, &rel.Until, &name, &code, &version, &enabled)
	if err == sql.ErrNoRows {
		return authenticator.ErrConflict
	}
	if err != nil {
		return err
	}
	if !rel.Contains(f.Span()) {
		return authenticator.ErrConflict
	}
	if old.ID != uuid.Nil && old.Position == f.Position {
		f.Value, f.Code, f.Dictionary = old.Value, old.Code, old.Dictionary
	} else {
		if !enabled || f.Dictionary != version {
			return authenticator.ErrVersion
		}
		f.Value, f.Code = name, code
	}
	return nil
}

// A signing snapshot is immutable across changes to its employment stage.
func previewWarnings(next personnel.Timeline, changed map[uuid.UUID]bool) (warnings []PreviewWarning, blocked bool) {
	for _, fact := range next {
		if fact.Void || fact.Kind == "employment" || (!changed[fact.Employment] && !changed[fact.ID]) {
			continue
		}
		stage, ok := next.Find(fact.Employment)
		code := ""
		switch {
		case ok && stage.Kind == "employment" && changed[stage.ID] && (stage.Void || !stage.Span().Contains(fact.Span())):
			code = "outside_employment"
			blocked = true
		case ok && !stage.Void && stage.Kind == "employment" && fact.Contract != nil && fact.Contract.Hire != stage.From:
			code = "signing_date_differs"
		}
		if code != "" {
			warnings = append(warnings, PreviewWarning{Code: code, Object: fact.ID, Kind: fact.Kind, org: fact.Org})
		}
	}
	return warnings, blocked
}

// Render dependent references under the identity viewing this preview.
// A single handoff hint hides the number and kinds of out-of-scope facts.
func (v *Preview) scopeWarnings(ctx context.Context, tx *sql.Tx, grant HRGrant) {
	var visible []PreviewWarning
	handoff := false
	for _, w := range v.Warnings {
		if includes(grant.Scope.Fields, []string{"employment", w.Kind}) && grant.covers(ctx, tx, w.org) {
			visible = append(visible, w)
		} else {
			handoff = true
		}
	}
	if handoff {
		visible = append(visible, PreviewWarning{Code: "refer_to_personnel"})
	}
	v.Warnings = visible
}

// Preview, review and activation use the same validation under the base lock.
// Unrelated revisions can advance only if the visible before/after digest still matches.
func previewHR(ctx context.Context, tx *sql.Tx, in Proposal, initial bool) (Preview, error) {
	var out Preview
	if in.Cancel != uuid.Nil && (in.Exclude || in.Candidate != uuid.Nil) || len(in.Changes) == 0 || len(in.Changes) > 100 {
		return out, engine.ErrInput
	}
	t, v, e := personnel.Load(ctx, tx, in.Person)
	if e != nil {
		return out, e
	}
	if initial && v != in.Version {
		return out, authenticator.ErrVersion
	}
	out.Before = inScope(t, in)
	out.Required = in.required()
	out.version = v
	next := slices.Clone(t)
	seen := map[uuid.UUID]bool{}
	for _, f := range in.Changes {
		if seen[f.ID] || f.ID == uuid.Nil || !slices.Contains(personnel.Kinds, f.Kind) {
			return out, engine.ErrInput
		}
		seen[f.ID] = true
		old, exists := t.Find(f.ID)
		if exists && (old.Kind != f.Kind || old.Membership != f.Membership || old.Org != f.Org || old.Void) {
			return out, authenticator.ErrConflict
		}
		if in.Exclude || in.Cancel != uuid.Nil {
			continue
		}
		if f.Void {
			if !exists {
				return out, engine.ErrInput
			}
			f = old
			f.Void = true
		} else {
			if f.Kind == "staff" {
				f.Value = strings.TrimSpace(f.Value)
			}
			if f.Kind != "employment" && f.Employment == uuid.Nil {
				for _, stage := range next {
					if stage.Kind == "employment" && !stage.Void && stage.Span().Covers(f.Span().From) {
						f.Employment = stage.ID
						break
					}
				}
			}
			if f.Kind == "position" {
				if in.Duty != uuid.Nil && exists && (f.From != old.From || f.Position != old.Position || f.PositionNone != old.PositionNone || f.Employment != old.Employment || f.Until == "" || old.Until != "") {
					return out, authenticator.ErrForbidden
				}
				if e = checkPosition(ctx, tx, in, &f, old); e != nil {
					return out, e
				}
			}
		}
		if exists {
			for i := range next {
				if next[i].ID == f.ID {
					next[i] = f
				}
			}
		} else {
			next = append(next, f)
		}
	}
	if in.Candidate != uuid.Nil {
		var kind string
		if e = tx.QueryRowContext(ctx, "SELECT source_kind FROM personnel_candidate WHERE id=? AND person_id=? AND state IN ('pending','conflict')", in.Candidate[:], in.Person[:]).Scan(&kind); e != nil || !slices.Contains(out.Required, kind) {
			return out, authenticator.ErrConflict
		}
	} else if in.Exclude {
		return out, engine.ErrInput
	}
	if in.Cancel != uuid.Nil {
		target, e := readHRRequest(ctx, tx, in.Cancel)
		if e != nil || target.In.Person != in.Person || target.State != "scheduled" || !reflect.DeepEqual(in.Changes, target.In.Changes) {
			return out, authenticator.ErrConflict
		}
	} else if !in.Exclude {
		if reflect.DeepEqual(t, next) && len(in.Files) == 0 {
			return out, authenticator.ErrConflict
		}
		var blocked bool
		out.Warnings, blocked = previewWarnings(next, seen)
		if e = next.Check(); e != nil {
			if !blocked || !errors.Is(e, authenticator.ErrConflict) {
				out.Warnings = nil
			}
			return out, e
		}
		if e = out.checkOccupancy(ctx, tx, in, next); e != nil {
			out.Warnings = nil
			return out, e
		}
	}
	out.After = inScope(next, in)
	out.facts = next
	expected := in.Preview
	in.Preview = ""
	// Bind dependent warnings to the reviewed revision without hashing hidden object IDs.
	digest := out
	digest.Warnings = nil
	inputs := []any{digest, in}
	if len(out.Warnings) > 0 {
		inputs = append(inputs, v)
	}
	raw, e := json.Marshal(inputs, json.Deterministic(true))
	if e != nil {
		return out, e
	}
	out.Token = fmt.Sprintf("%x", sha256.Sum256(raw))
	if !initial && out.Token != expected {
		return out, authenticator.ErrVersion
	}
	return out, nil
}
func (out *Preview) checkOccupancy(ctx context.Context, tx *sql.Tx, in Proposal, next personnel.Timeline) error {
	rows, e := tx.QueryContext(ctx, `SELECT person_id,facts,0 FROM personnel_root WHERE base_id=? AND person_id<>?
 UNION ALL SELECT person_id,proposal->'$.changes',1 FROM personnel_request WHERE base_id=? AND state='scheduled' AND id<>?`, in.Base[:], in.Person[:], in.Base[:], in.ID[:])
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var person uuid.UUID
		var raw []byte
		var t personnel.Timeline
		var scheduled bool
		if e = rows.Scan(&person, &raw, &scheduled); e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &t); e != nil {
			return e
		}
		for _, other := range t {
			if person == in.Person && scheduled {
				for _, f := range in.Changes {
					if f.ID == other.ID || f.Employment == other.ID || other.Employment == f.ID || f.Kind == other.Kind && f.Membership == other.Membership && f.Span().Overlaps(other.Span()) {
						return authenticator.ErrConflict
					}
				}
				continue
			}
			for _, f := range next {
				if f.Collision(other) {
					// Never identify the other person or disclose unrelated facts.
					if slices.ContainsFunc(in.Changes, func(c personnel.Fact) bool { return c.ID == f.ID && c.Kind == f.Kind }) {
						out.Conflict = f.Kind + "_occupied"
					}
					return authenticator.ErrConflict
				}
			}
		}
	}
	return rows.Err()
}
