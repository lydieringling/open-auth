package platform

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/session"
)

type RetainedRelation struct {
	ID           uuid.UUID `json:"id"`
	Organization string    `json:"organization"`
}

type RequestImpact struct {
	OldOrganization     string              `json:"old_organization,omitempty"`
	OldMembership       *uuid.UUID          `json:"old_membership_id,omitempty"`
	Duty                *uuid.UUID          `json:"duty_id,omitempty"`
	RetainedMemberships *[]RetainedRelation `json:"retained_memberships,omitzero"`
	RetainedDuties      *[]RetainedRelation `json:"retained_duties,omitzero"`
	RetainedTruncated   bool                `json:"retained_truncated,omitempty"`
	BootstrapMembership *bool               `json:"bootstrap_membership,omitempty"`
}

func requestDetails(ctx context.Context, tx *sql.Tx, a session.Actor, org uuid.UUID, view string, out []RequestView) error {
	row := out[0]
	allSides := view == "personal" || (a.System && org == uuid.Nil)
	steps, err := requestProgress(ctx, tx, row.ID, org, allSides)
	if err != nil {
		return err
	}
	stepsScope := "workspace"
	if allSides {
		stepsScope = "request"
	}
	var impact *RequestImpact
	if row.State == "pending" {
		impact, err = readRequestImpact(ctx, tx, a, org, row.ID, view)
		if err != nil {
			return err
		}
	}
	for i := range out {
		out[i].Steps, out[i].StepsScope, out[i].Impact = steps, stepsScope, impact
	}
	return nil
}

func readRequestImpact(ctx context.Context, tx *sql.Tx, a session.Actor, org, id uuid.UUID, view string) (*RequestImpact, error) {
	var out RequestImpact
	var subject, old, oldOrg, duty, dutyOrg uuid.UUID
	var oldName, dutyOrgName string
	if err := tx.QueryRowContext(ctx, `SELECT r.subject_id,m.id,m.org_id,COALESCE(mo.name,''),d.id,d.org_id,COALESCE(do.name,''),r.bootstrap_membership
		FROM approval_request r LEFT JOIN membership m ON m.id=r.old_membership_id
		LEFT JOIN organization mo ON mo.id=m.org_id LEFT JOIN admin_duty d ON d.id=r.duty_id
		LEFT JOIN organization do ON do.id=d.org_id WHERE r.id=?`, id[:]).
		Scan(&subject, &old, &oldOrg, &oldName, &duty, &dutyOrg, &dutyOrgName, &out.BootstrapMembership); err != nil {
		return nil, err
	}
	// An application can refer to a specific relationship even when the viewer
	// cannot read the subject's other relationships. Only disclose it within the
	// subject's own view, the global system view, or its own organization scope.
	self := subject != uuid.Nil && subject == a.ID
	global := a.System && org == uuid.Nil
	if old != uuid.Nil && (view == "personal" || global || oldOrg == org) {
		out.OldMembership, out.OldOrganization = &old, oldName
	}
	if duty != uuid.Nil && (view == "personal" || global || dutyOrg == org) {
		out.Duty, out.OldOrganization = &duty, dutyOrgName
	}
	if subject != uuid.Nil && (self || global) {
		memberships, truncated, err := retainedRelations(ctx, tx, subject, old, "membership")
		if err != nil {
			return nil, err
		}
		duties, dutiesTruncated, err := retainedRelations(ctx, tx, subject, duty, "admin_duty")
		if err != nil {
			return nil, err
		}
		out.RetainedMemberships, out.RetainedDuties = &memberships, &duties
		out.RetainedTruncated = truncated || dutiesTruncated
	}
	return &out, nil
}

func retainedRelations(ctx context.Context, tx *sql.Tx, subject, removing uuid.UUID, table string) ([]RetainedRelation, bool, error) {
	const limit = 100
	rows, err := tx.QueryContext(ctx, `SELECT r.id,o.name FROM `+table+` r JOIN organization o ON o.id=r.org_id
		WHERE r.account_id=? AND r.id<>? AND r.live_slot=1 AND o.state='active' ORDER BY o.name,r.id LIMIT ?`, subject[:], removing[:], limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []RetainedRelation{}
	for rows.Next() {
		var relation RetainedRelation
		if err := rows.Scan(&relation.ID, &relation.Organization); err != nil {
			return nil, false, err
		}
		out = append(out, relation)
	}
	if len(out) > limit {
		return out[:limit], true, rows.Err()
	}
	return out, false, rows.Err()
}
