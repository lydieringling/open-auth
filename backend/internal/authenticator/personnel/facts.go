// Package personnel owns verified, effective-dated personnel facts. A revision
// is an immutable full timeline. Object keys survive corrections and voids.
package personnel

import (
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/engine"
)

var Calendar = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic(err)
	}
	return loc
}()
var number = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var Kinds = []string{"employment", "staff", "type", "position", "contract"}
var Fields = []string{"staff_number", "personnel_type", "employment_start", "employment_until", "employment_status", "position", "probation_period", "contract_period"}

type Period struct {
	Kind  string `json:"kind"`
	From  string `json:"from,omitempty"`
	Until string `json:"until,omitempty"`
}
type Contract struct {
	Number   string    `json:"number"`
	Type     string    `json:"type"`
	Hire     string    `json:"employment_start"`
	Position string    `json:"signed_position"`
	Previous uuid.UUID `json:"previous_id,omitzero"`
	Period   Period    `json:"contract_period"`
	Trial    Period    `json:"probation_period"`
}
type Fact struct {
	ID           uuid.UUID `json:"id"`
	Kind         string    `json:"kind"`
	Employment   uuid.UUID `json:"employment_id,omitzero"`
	From         string    `json:"from"`
	Until        string    `json:"until,omitempty"`
	Value        string    `json:"value,omitempty"`
	Membership   uuid.UUID `json:"membership_id,omitzero"`
	Org          uuid.UUID `json:"org_id,omitzero"`
	Position     uuid.UUID `json:"position_id,omitzero"`
	PositionNone bool      `json:"position_none,omitzero"`
	Code         string    `json:"position_code,omitempty"`
	Dictionary   uint64    `json:"dictionary_version,string,omitzero"`
	Contract     *Contract `json:"contract,omitempty"`
	Void         bool      `json:"void,omitzero"`
}
type Timeline []Fact
type Interval struct {
	From  time.Time  `json:"from"`
	Until *time.Time `json:"until,omitempty"`
}

func Day(s string) time.Time {
	t, e := time.ParseInLocation(time.DateOnly, s, Calendar)
	if e != nil || t.Year() < 1000 || t.Year() > 9999 {
		return time.Time{}
	}
	return t.UTC()
}
func stamp(s string) time.Time {
	t, e := time.Parse(time.RFC3339Nano, s)
	if e != nil || t.Year() < 1000 || t.Year() > 9999 || t.Nanosecond()%1000 != 0 || !strings.HasSuffix(s, "Z") {
		return time.Time{}
	}
	return t.UTC()
}
func (f Fact) Span() Interval {
	parse := Day
	if f.Kind == "position" {
		parse = stamp
	}
	x := Interval{From: parse(f.From)}
	if f.Until != "" {
		end := parse(f.Until)
		x.Until = &end
	}
	return x
}
func (x Interval) Valid() bool {
	return !x.From.IsZero() && (x.Until == nil || x.From.Before(*x.Until))
}
func (x Interval) Covers(t time.Time) bool {
	return !t.Before(x.From) && (x.Until == nil || t.Before(*x.Until))
}
func (x Interval) Contains(y Interval) bool {
	return x.Covers(y.From) && (x.Until == nil || y.Until != nil && !x.Until.Before(*y.Until))
}
func (x Interval) Overlaps(y Interval) bool {
	return (x.Until == nil || y.From.Before(*x.Until)) && (y.Until == nil || x.From.Before(*y.Until))
}
func (p Period) valid(trial bool) bool {
	if trial && p.Kind == "none" {
		return p.From == "" && p.Until == ""
	}
	return (p.Kind == "fixed" && p.Until != "" || !trial && p.Kind == "indefinite" && p.Until == "") && Fact{From: p.From, Until: p.Until}.Span().Valid()
}
func (c *Contract) valid(f Fact) bool {
	if c == nil || strings.TrimSpace(c.Number) == "" || len(c.Number) > 128 || strings.TrimSpace(c.Type) == "" || Day(c.Hire).IsZero() || strings.TrimSpace(c.Position) == "" || !c.Period.valid(false) || !c.Trial.valid(true) {
		return false
	}
	signed := Fact{From: c.Period.From, Until: c.Period.Until}.Span()
	return f.From == c.Period.From && signed.Contains(f.Span()) && (c.Trial.Kind == "none" || signed.Contains(Fact{From: c.Trial.From, Until: c.Trial.Until}.Span()))
}
func (t Timeline) Find(id uuid.UUID) (Fact, bool) {
	for _, f := range t {
		if f.ID == id {
			return f, true
		}
	}
	return Fact{}, false
}
func (t Timeline) Check() error {
	seen := map[uuid.UUID]bool{}
	for i, f := range t {
		if f.ID == uuid.Nil || seen[f.ID] || !slices.Contains(Kinds, f.Kind) {
			return engine.ErrInput
		}
		seen[f.ID] = true
		if f.Void {
			continue
		}
		span := f.Span()
		if !span.Valid() || f.Kind != "contract" && f.Contract != nil || f.Kind != "position" && (f.Membership != uuid.Nil || f.Org != uuid.Nil || f.Position != uuid.Nil || f.PositionNone || f.Dictionary != 0 || f.Code != "") {
			return engine.ErrInput
		}
		if f.Kind != "employment" {
			parent, ok := t.Find(f.Employment)
			if !ok || parent.Void || parent.Kind != "employment" || !parent.Span().Contains(span) {
				return authenticator.ErrConflict
			}
		} else if f.Employment != uuid.Nil || f.Value != "" {
			return engine.ErrInput
		}
		switch f.Kind {
		case "type":
			if strings.TrimSpace(f.Value) == "" || len(f.Value) > 160 {
				return engine.ErrInput
			}
		case "staff":
			if !number.MatchString(f.Value) {
				return engine.ErrInput
			}
		case "position":
			if f.Membership == uuid.Nil || f.Org == uuid.Nil || !f.validPosition() {
				return engine.ErrInput
			}
		case "contract":
			if !f.Contract.valid(f) || f.Value != "" {
				return engine.ErrInput
			}
			if f.Contract.Previous != uuid.Nil {
				prev, ok := t.Find(f.Contract.Previous)
				if !ok || prev.Kind != "contract" || prev.Void || prev.Employment != f.Employment || prev.Until == "" || prev.Until > f.From {
					return authenticator.ErrConflict
				}
			}
		}
		for _, other := range t[:i] {
			if other.Void || other.Kind != f.Kind {
				continue
			}
			if f.Membership == other.Membership && span.Overlaps(other.Span()) || f.Collision(other) {
				return authenticator.ErrConflict
			}
		}
	}
	return nil
}
func (f Fact) validPosition() bool {
	if f.PositionNone {
		return f.Position == uuid.Nil && f.Dictionary == 0 && f.Value == "" && f.Code == ""
	}
	return f.Position != uuid.Nil && f.Dictionary != 0 && f.Value != "" && f.Code != ""
}

func (f Fact) Collision(o Fact) bool {
	if f.Void || o.Void || o.Kind != f.Kind {
		return false
	}
	switch f.Kind {
	case "staff":
		return strings.EqualFold(strings.TrimSpace(f.Value), strings.TrimSpace(o.Value)) && f.Span().Overlaps(o.Span())
	case "contract":
		return f.Contract != nil && o.Contract != nil && strings.EqualFold(strings.TrimSpace(f.Contract.Number), strings.TrimSpace(o.Contract.Number))
	}
	return false
}
func (t Timeline) Boundaries() []time.Time {
	var out []time.Time
	for _, f := range t {
		if f.Void {
			continue
		}
		x := f.Span()
		out = append(out, x.From)
		if x.Until != nil {
			out = append(out, *x.Until)
		}
		if f.Contract != nil && f.Contract.Trial.Kind == "fixed" {
			out = append(out, Day(f.Contract.Trial.From), Day(f.Contract.Trial.Until))
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}

type Field struct {
	State string `json:"state"`
	Value any    `json:"value"`
}
type Assignment struct {
	Membership uuid.UUID `json:"membership_id"`
	Code       string    `json:"code,omitempty"`
	Name       string    `json:"name,omitempty"`
	From       string    `json:"from"`
	Until      string    `json:"until,omitempty"`
	State      string    `json:"state,omitempty"`
}

func (t Timeline) Project(at time.Time, fields []string, relations []uuid.UUID, unverified []string) map[string]Field {
	out := map[string]Field{}
	for _, key := range fields {
		out[key] = Field{"unknown", nil}
		if slices.Contains(unverified, key) {
			out[key] = Field{"unverified", nil}
		}
	}
	set := func(k, s string, v any) {
		if _, ok := out[k]; ok {
			out[k] = Field{s, v}
		}
	}
	var positions []Assignment
	withoutPosition := 0
	employed, separated := false, false
	for _, f := range t {
		if f.Void {
			continue
		}
		x := f.Span()
		if !x.Covers(at) {
			if f.Kind == "employment" && x.Until != nil && !at.Before(*x.Until) {
				separated = true
			}
			continue
		}
		switch f.Kind {
		case "employment":
			employed = true
			set("employment_start", "verified", f.From)
			if f.Until == "" {
				set("employment_until", "open", nil)
			} else {
				set("employment_until", "verified", f.Until)
			}
		case "staff":
			set("staff_number", "verified", f.Value)
		case "type":
			set("personnel_type", "verified", f.Value)
		case "position":
			if slices.Contains(relations, f.Membership) {
				assignment := Assignment{Membership: f.Membership, Code: f.Code, Name: f.Value, From: f.From, Until: f.Until}
				if f.PositionNone {
					assignment.State = "none"
					withoutPosition++
				}
				positions = append(positions, assignment)
			}
		case "contract":
			c := f.Contract
			set("contract_period", "verified", map[string]any{"kind": c.Period.Kind, "from": c.Period.From, "until": c.Period.Until, "effective_until": f.Until})
			if c.Trial.Kind == "none" {
				set("probation_period", "none", nil)
			} else {
				p := c.Trial
				if f.Until != "" && f.Until < p.Until {
					p.Until = f.Until
				}
				if p.From < p.Until {
					set("probation_period", "verified", p)
				} else {
					set("probation_period", "none", nil)
				}
			}
		}
	}
	if withoutPosition > 0 && withoutPosition == len(relations) {
		set("position", "none", nil)
	} else if len(positions) > 0 {
		set("position", "verified", positions)
	}
	if employed {
		set("employment_status", "verified", "employed")
	} else if separated {
		set("employment_status", "verified", "separated")
	}
	return out
}
