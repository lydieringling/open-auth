package platform

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type SummaryScope struct {
	Kind string     `json:"kind"`
	Org  *uuid.UUID `json:"acting_org_id,omitempty"`
	Name string     `json:"name,omitempty"`
}

type WorkbenchSummary struct {
	Scope       SummaryScope     `json:"scope"`
	Counts      map[string]int64 `json:"counts"`
	GeneratedAt time.Time        `json:"generated_at"`
}

func (p *Service) Summary(ctx context.Context, a session.Actor, scope string, org uuid.UUID) (WorkbenchSummary, error) {
	out := WorkbenchSummary{Scope: SummaryScope{Kind: scope}, Counts: make(map[string]int64)}
	switch scope {
	case "personal", "system":
		if org != uuid.Nil {
			return out, engine.ErrInput
		}
	case "organization":
		if org == uuid.Nil {
			return out, engine.ErrInput
		}
	default:
		return out, engine.ErrInput
	}
	if a.CrossBase || (scope == "system" && !a.System) {
		return out, authenticator.ErrForbidden
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	if scope == "organization" {
		if _, err := organization.ActiveDuty(ctx, tx, a.ID, org); err != nil {
			return out, err
		}
		node, err := organization.Read(ctx, tx, org, false)
		if err != nil {
			return out, err
		}
		out.Scope.Org, out.Scope.Name = &org, node.Name
	}
	if err := out.count(ctx, tx, a, org); err != nil {
		return out, err
	}
	out.GeneratedAt = time.Now().UTC()
	return out, tx.Commit()
}

func (out *WorkbenchSummary) count(ctx context.Context, tx *sql.Tx, a session.Actor, org uuid.UUID) error {
	if out.Scope.Kind == "personal" {
		var pending int64
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM approval_request r WHERE `+personalRequestScope+`
			AND r.state='pending' AND r.expires_at>UTC_TIMESTAMP(6)`, a.ID[:], a.ID[:]).Scan(&pending); err != nil {
			return err
		}
		out.Counts["requests_pending"] = pending
		if !a.System {
			grants, e := hrGrants(ctx, tx, " AND g.account_id=? AND g.role IN ('lead','reviewer')", a.ID[:])
			if e != nil {
				return e
			}
			if len(grants) > 0 {
				ids, e := hrIDs(ctx, tx, "SELECT id FROM personnel_request WHERE base_id=? AND state='pending' AND expires_at>UTC_TIMESTAMP(6) AND applicant<>?", grants[0].Base[:], a.ID[:])
				if e != nil {
					return e
				}
				var count int64
				for _, id := range ids {
					r, e := readHRRequest(ctx, tx, id)
					if e != nil {
						return e
					}
					if r.In.authorized(ctx, tx, r.Applicant, r.In.Grant, false) != nil {
						continue
					}
					for _, g := range grants {
						if r.In.authorized(ctx, tx, a.ID, g.ID, true) == nil {
							count++
							break
						}
					}
				}
				out.Counts["personnel_actionable"] = count
			}
		}
		return nil
	}
	var approvals, activations int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM approval_request r JOIN approval_step s ON s.request_id=r.id
		WHERE `+requestStepScope+` AND `+workRequestScope+` AND `+actionableStep, workRequestArgs(a, org)...).Scan(&approvals); err != nil {
		return err
	}
	// Every currently eligible target appears once in the unfiltered activation queue.
	// Issued actions affect the row's label, but do not remove it from the queue.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM account target JOIN engine_subject e ON e.account_id=target.id
		JOIN recovery_state g ON g.singleton=1 WHERE `+activationTargets, activationTargetArgs(a, org)...).Scan(&activations); err != nil {
		return err
	}
	out.Counts["approvals_actionable"], out.Counts["activations_actionable"] = approvals, activations
	if out.Scope.Kind == "organization" {
		var members, children, duties int64
		err := tx.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM membership WHERE org_id=? AND live_slot=1),
			(SELECT COUNT(*) FROM organization WHERE parent_id=? AND state='active'),
			(SELECT COUNT(*) FROM admin_duty WHERE org_id=? AND live_slot=1)`, org[:], org[:], org[:]).Scan(&members, &children, &duties)
		out.Counts["members_direct"], out.Counts["children_organizations"], out.Counts["duties_active"] = members, children, duties
		return err
	}
	var orgs, accounts, apps, invitations int64
	err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM organization WHERE state='active'),
		(SELECT COUNT(*) FROM account WHERE state='active'),
		(SELECT COUNT(*) FROM app_registration WHERE state='active'),
		(SELECT COUNT(*) FROM approval_request WHERE kind='bootstrap' AND state='pending' AND expires_at>UTC_TIMESTAMP(6))`).
		Scan(&orgs, &accounts, &apps, &invitations)
	out.Counts["organizations_active"], out.Counts["accounts_active"], out.Counts["registrations_active"], out.Counts["pending_base_invitations"] = orgs, accounts, apps, invitations
	return err
}
