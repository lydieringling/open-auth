package platform

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
)

func beginHRWriteAudit(ctx context.Context, a session.Actor, action string) *dbx.AuditFields {
	audit := dbx.RequestAudit(ctx)
	*audit = dbx.AuditFields{Actor: a.ID, Action: action}
	return audit
}

func auditedHRGrant(ctx context.Context, tx *sql.Tx, actor, base, id uuid.UUID, audit *dbx.AuditFields) (HRGrant, error) {
	g, err := hrGrant(ctx, tx, id, actor, base)
	if audit.SafeDetails == nil {
		return g, err
	}
	audit.SafeDetails["requested_grant_id"] = id
	if err == nil {
		audit.SafeDetails["grant_id"] = g.ID
		audit.SafeDetails["grant_version"] = g.Version
	} else if errors.Is(err, authenticator.ErrForbidden) && id != uuid.Nil {
		record, lookupErr := readHRGrantRecord(ctx, tx, id)
		if lookupErr == nil && record.Base == base && record.Account == actor {
			audit.SafeDetails["grant_id"] = record.ID
			audit.SafeDetails["grant_version"] = record.Version
			audit.SafeDetails["grant_state"] = record.State
		}
	}
	return g, err
}

func scopeHRSharingAudit(ctx context.Context, tx *sql.Tx, audit *dbx.AuditFields, base, registration uuid.UUID, expected uint64, policy memberfeed.Policy) error {
	var version uint64
	err := tx.QueryRowContext(ctx, "SELECT version FROM app_registration WHERE id=? AND base_id=? FOR SHARE", registration[:], base[:]).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	audit.ScopeOrg, audit.Registration = base, registration
	audit.SafeDetails = map[string]any{
		"expected_version": expected, "registration_version": version,
		"requested_read":      slices.DeleteFunc(slices.Clone(policy.Read), func(field string) bool { return !slices.Contains(personnel.Fields, field) }),
		"requested_subscribe": slices.DeleteFunc(slices.Clone(policy.Subscribe), func(field string) bool { return !slices.Contains(personnel.Fields, field) }),
	}
	return nil
}

func hrActingOrg(in Proposal) uuid.UUID {
	if in.Duty != uuid.Nil {
		return in.Org
	}
	return in.Base
}

func hrProposalAuditDetails(in Proposal) map[string]any {
	return map[string]any{
		"personnel_request_id": in.ID, "grant_id": in.Grant, "duty_id": in.Duty,
		"original_version": in.Version, "effective_at": in.Effective, "fields": in.changedKinds(),
		"proposal_ref": in.ID, "candidate_id": in.Candidate, "cancel_request_id": in.Cancel,
	}
}

func collectHRAudit(ctx context.Context, a session.Actor, q HRQuery) *dbx.AuditFields {
	audit := dbx.RequestAudit(ctx)
	audit.Actor, audit.ScopeOrg, audit.Subject = a.ID, q.Base, q.Person
	audit.Registration = q.Registration
	audit.ActingOrg = uuid.Nil
	if q.View == "self" {
		audit.ScopeOrg, audit.Subject = uuid.Nil, a.ID
	}
	switch q.View {
	case "self", "people", "history", "export", "positions", "candidates", "audit", "requests", "tasks",
		"grants", "grant_history", "draft_files", "files", "download", "registrations", "sharing_orgs", "sharing_detail", "sharing_tree", "preview":
		audit.Action = "personnel_" + q.View
	default:
		audit.Action = "personnel_query"
	}
	audit.SafeDetails = map[string]any{
		"grant_id": q.Grant, "duty_id": q.Duty, "personnel_request_id": q.Request,
		"file_id": q.File, "revision": q.Revision,
	}
	switch q.View {
	case "history":
		audit.SafeDetails["required_fields"] = []string{"history"}
	case "export":
		audit.SafeDetails["required_fields"] = []string{"export"}
	case "audit":
		audit.SafeDetails["required_fields"] = []string{"audit"}
	case "files", "download", "draft_files":
		audit.SafeDetails["required_fields"] = []string{"files"}
	case "positions":
		audit.SafeDetails["required_fields"] = []string{"position"}
	}
	return audit
}
