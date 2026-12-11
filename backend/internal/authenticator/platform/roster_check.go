package platform

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type RosterCandidate struct {
	SourceID string    `json:"source_person_id"`
	Name     string    `json:"display_name"`
	Org      uuid.UUID `json:"organization_id"`
	Account  uuid.UUID `json:"account_id"`
}

type RosterIssue struct {
	Row  int    `json:"row"`
	Code string `json:"code"`
}

type RosterCheck struct {
	Date     string        `json:"as_of"`
	TimeZone string        `json:"time_zone"`
	Source   string        `json:"source"`
	Rows     int           `json:"rows"`
	Issues   []RosterIssue `json:"issues"`
}

func (p *Service) CheckRoster(ctx context.Context, a session.Actor, org uuid.UUID, date, zone, source string, at time.Time, candidates []RosterCandidate) (RosterCheck, error) {
	out := RosterCheck{Date: date, TimeZone: zone, Source: source, Rows: len(candidates), Issues: []RosterIssue{}}
	if org == uuid.Nil || strings.TrimSpace(source) == "" || len(source) > 160 || len(candidates) == 0 || len(candidates) > 100 {
		return out, engine.ErrInput
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	path, err := organization.Hierarchy(ctx, tx, org)
	if err != nil {
		return out, err
	}
	if _, err := organization.RequireDuty(ctx, tx, a, org); err != nil {
		return out, err
	}
	base := path[0].ID
	baseScope := org == base
	type relationship struct {
		person string
		org    uuid.UUID
	}
	bySource := map[string]uuid.UUID{}
	byAccount := map[uuid.UUID]string{}
	displayNames := map[string]string{}
	seen := map[relationship]bool{}
	issue := func(index int, code string) {
		out.Issues = append(out.Issues, RosterIssue{Row: index + 1, Code: code})
	}
	for index, candidate := range candidates {
		candidate.SourceID, candidate.Name = strings.TrimSpace(candidate.SourceID), strings.TrimSpace(candidate.Name)
		if candidate.SourceID == "" || len(candidate.SourceID) > 160 || candidate.Name == "" || len([]rune(candidate.Name)) > 160 || candidate.Org == uuid.Nil {
			issue(index, "invalid_row")
			continue
		}
		name := strings.ToLower(candidate.Name)
		if previous, ok := displayNames[name]; ok && previous != candidate.SourceID {
			issue(index, "same_display_name")
		}
		displayNames[name] = candidate.SourceID
		relation := relationship{candidate.SourceID, candidate.Org}
		if seen[relation] {
			issue(index, "duplicate_relationship")
		}
		seen[relation] = true
		if candidate.Account != uuid.Nil {
			sourceAccount := bySource[candidate.SourceID]
			accountSource := byAccount[candidate.Account]
			if (sourceAccount != uuid.Nil && sourceAccount != candidate.Account) || (accountSource != "" && accountSource != candidate.SourceID) {
				issue(index, "account_mapping_conflict")
			}
			bySource[candidate.SourceID], byAccount[candidate.Account] = candidate.Account, candidate.SourceID
		}
		target, err := organization.Hierarchy(ctx, tx, candidate.Org)
		if err != nil && err != authenticator.ErrMissing {
			return out, err
		}
		if err != nil || target[0].ID != base || (!a.System && !baseScope && candidate.Org != org) {
			issue(index, "unknown_organization")
			continue
		}
		if candidate.Account == uuid.Nil {
			issue(index, "account_requires_confirmation")
			continue
		}
		var mapped, effective bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account a WHERE a.id=? AND a.home_base_id=? AND a.kind='standard'
			AND NOT EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id)),
			EXISTS(SELECT 1 FROM membership m WHERE m.account_id=? AND m.org_id=? AND m.started_at<=? AND (m.ended_at IS NULL OR m.ended_at>?))`,
			candidate.Account[:], base[:], candidate.Account[:], candidate.Org[:], at, at).Scan(&mapped, &effective); err != nil {
			return out, err
		}
		if !mapped {
			issue(index, "account_outside_scope")
		} else if !effective {
			issue(index, "relationship_difference")
		}
	}
	if err := dbx.AuditRead(ctx, tx, a.ID, org, uuid.Nil, uuid.Nil, "roster_check"); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
