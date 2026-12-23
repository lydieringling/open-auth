package appstreams

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

var staffNumber = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type personnelPage struct {
	Person  string                     `json:"person_id"`
	Version string                     `json:"version"`
	At      time.Time                  `json:"as_of"`
	Fields  map[string]json.RawMessage `json:"fields"`
	History []json.RawMessage          `json:"history"`
}

func validatePendingPersonnel(ctx context.Context, conn *sql.Conn, owner string, s status, seq uint64) error {
	// A previous consumer may have staged a batch before its ACK failed.
	rows, err := conn.QueryContext(ctx, `SELECT v.object_key,v.payload FROM open_auth_member_stream_value v WHERE v.owner=? AND EXISTS (
 SELECT 1 FROM open_auth_member_stream_review r WHERE r.owner=v.owner AND r.object_key=v.object_key AND r.epoch=? AND r.seq>? AND r.seq<=?)`,
		owner, s.Epoch, s.Ack, seq)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return err
		}
		var end time.Time
		if _, valid := parsePersonnelPage(raw, key, s.Policy.Subscribe, &end); !valid {
			return ErrRebuild
		}
	}
	return rows.Err()
}

func parsePersonnelPage(raw json.RawMessage, key string, authorized []string, end *time.Time) (personnelPage, bool) {
	var p personnelPage
	if jsonv2.Unmarshal(raw, &p, jsonv2.RejectUnknownMembers(true)) != nil || p.Person != key || p.Version == "" || p.At.IsZero() ||
		p.Fields == nil || p.History == nil || len(p.Fields)+len(p.History) == 0 || len(p.Fields) > 0 && !validFields(p.Fields, authorized) {
		return p, false
	}
	for _, raw := range p.History {
		var part struct {
			From   time.Time                  `json:"from"`
			Until  time.Time                  `json:"until"`
			Fields map[string]json.RawMessage `json:"fields"`
		}
		if jsonv2.Unmarshal(raw, &part, jsonv2.RejectUnknownMembers(true)) != nil || part.From.IsZero() || !part.From.Before(part.Until) ||
			part.From.Before(*end) || part.Until.After(p.At) || !validFields(part.Fields, authorized) {
			return p, false
		}
		*end = part.Until
	}
	return p, true
}

func validFields(fields map[string]json.RawMessage, authorized []string) bool {
	if len(fields) != len(authorized) {
		return false
	}
	for name, raw := range fields {
		var field struct {
			State string          `json:"state"`
			Value json.RawMessage `json:"value"`
		}
		if !slices.Contains(authorized, name) || jsonv2.Unmarshal(raw, &field, jsonv2.RejectUnknownMembers(true)) != nil || len(field.Value) == 0 {
			return false
		}
		switch name {
		case "staff_number", "personnel_type", "employment_start", "employment_until", "employment_status", "position", "probation_period", "contract_period":
		default:
			return false
		}
		null := bytes.Equal(field.Value, []byte("null"))
		switch field.State {
		case "unknown", "unverified":
			if !null {
				return false
			}
		case "none":
			if !null || name != "position" && name != "probation_period" {
				return false
			}
		case "open":
			if !null || name != "employment_until" {
				return false
			}
		case "verified":
			if null || !validVerifiedValue(name, field.Value) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validPersonnelDate(s string) bool {
	d, err := time.Parse(time.DateOnly, s)
	return err == nil && d.Year() >= 1000 && d.Format(time.DateOnly) == s
}

func validVerifiedValue(name string, raw json.RawMessage) bool {
	switch name {
	case "position":
		return validAssignments(raw)
	case "probation_period", "contract_period":
		return validPeriod(name, raw)
	}
	var value string
	if jsonv2.Unmarshal(raw, &value) != nil {
		return false
	}
	switch name {
	case "staff_number":
		return staffNumber.MatchString(value)
	case "personnel_type":
		return strings.TrimSpace(value) != "" && len(value) <= 160
	case "employment_start", "employment_until":
		return validPersonnelDate(value)
	case "employment_status":
		return value == "employed" || value == "separated"
	}
	return false
}

func validPeriod(name string, raw json.RawMessage) bool {
	var p struct {
		Kind           string          `json:"kind"`
		From           string          `json:"from"`
		Until          *string         `json:"until"`
		EffectiveUntil json.RawMessage `json:"effective_until"`
	}
	if jsonv2.Unmarshal(raw, &p, jsonv2.RejectUnknownMembers(true)) != nil || !validPersonnelDate(p.From) || p.Until == nil {
		return false
	}
	fixed := p.Kind == "fixed" && validPersonnelDate(*p.Until) && p.From < *p.Until
	if name == "probation_period" {
		return fixed && p.EffectiveUntil == nil
	}
	var effective string
	if bytes.Equal(p.EffectiveUntil, []byte("null")) || jsonv2.Unmarshal(p.EffectiveUntil, &effective) != nil {
		return false
	}
	effectiveBound := validPersonnelDate(effective) && p.From < effective
	return fixed && effectiveBound && effective <= *p.Until ||
		p.Kind == "indefinite" && *p.Until == "" && (effective == "" || effectiveBound)
}

func validAssignments(raw json.RawMessage) bool {
	var assignments []struct {
		Membership string          `json:"membership_id"`
		Code       json.RawMessage `json:"code"`
		Name       json.RawMessage `json:"name"`
		From       string          `json:"from"`
		Until      json.RawMessage `json:"until"`
		State      json.RawMessage `json:"state"`
	}
	if jsonv2.Unmarshal(raw, &assignments, jsonv2.RejectUnknownMembers(true)) != nil || len(assignments) == 0 {
		return false
	}
	seen := make(map[uuid.UUID]bool, len(assignments))
	for _, a := range assignments {
		id, err := uuid.Parse(a.Membership)
		from, valid := assignmentTime(a.From)
		if err != nil || id == uuid.Nil || id.String() != a.Membership || seen[id] || !valid {
			return false
		}
		seen[id] = true
		if a.Until != nil {
			var s string
			if jsonv2.Unmarshal(a.Until, &s) != nil {
				return false
			}
			if until, valid := assignmentTime(s); !valid || !from.Before(until) {
				return false
			}
		}
		if a.State != nil {
			var state string
			if jsonv2.Unmarshal(a.State, &state) != nil || state != "none" || a.Code != nil || a.Name != nil {
				return false
			}
		} else {
			var code, name string
			if jsonv2.Unmarshal(a.Code, &code) != nil || code == "" || jsonv2.Unmarshal(a.Name, &name) != nil || name == "" {
				return false
			}
		}
	}
	return true
}

func assignmentTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil && t.Year() >= 1000 && t.Nanosecond()%1000 == 0 && strings.HasSuffix(s, "Z")
}
