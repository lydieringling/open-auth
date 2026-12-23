package platform

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
)

type hrGrantEvent struct {
	operation, actor, authority uuid.UUID
	authorityKind               string
	action, reason, reasonCode  string
	at                          time.Time
}

func readHRGrantRecord(ctx context.Context, tx *sql.Tx, id uuid.UUID) (HRGrantRecord, error) {
	var grant HRGrantRecord
	var scope []byte
	grant.ID = id
	err := tx.QueryRowContext(ctx, `SELECT base_id,account_id,issuer,authority,role,scope,valid_from,valid_until,version,state
		FROM personnel_grant WHERE id=?`, id[:]).Scan(&grant.Base, &grant.Account, &grant.Issuer, &grant.Authority,
		&grant.Role, &scope, &grant.From, &grant.Until, &grant.Version, &grant.State)
	if err != nil {
		return grant, operation.DomainError(err)
	}
	return grant, json.Unmarshal(scope, &grant.Scope)
}

func recordHRGrantChange(ctx context.Context, tx *sql.Tx, prior HRGrantRecord, state string, event hrGrantEvent) error {
	version := prior.Version + 1
	_, err := tx.ExecContext(ctx, `INSERT INTO personnel_grant_transition(grant_id,version,operation_id,reason)
		VALUES(?,?,?,?)`, prior.ID[:], version, event.operation[:], event.reason)
	if err != nil {
		return err
	}
	details := map[string]any{
		"grant_id": prior.ID, "grant_version": version, "previous_version": prior.Version,
		"grant_authority_id": prior.Authority, "grant_role": prior.Role, "authority_id": event.authority,
		"authority_kind": event.authorityKind, "issuer_id": prior.Issuer, "reason_code": event.reasonCode,
		"reason_version": version, "grant_scope": prior.Scope, "valid_from": prior.From, "valid_until": prior.Until,
		"state": state, "previous_state": prior.State, "effective_at": event.at,
	}
	if prior.Version != 0 {
		details["previous_scope"] = prior.Scope
	}
	if err := operation.AuditDetails(ctx, tx, event.actor, prior.Base, prior.Account, uuid.Nil, event.operation, event.action, details); err != nil {
		return err
	}
	log := memberactivity.Log{Operation: event.operation, Actor: event.actor, Org: prior.Base}
	return log.Record(ctx, tx, prior.Account, memberactivity.Change{
		Reference: prior.ID, Category: "personnel", Action: "personnel_grant", Result: state, EffectiveAt: &event.at,
	})
}

func changeAutomaticHRGrant(ctx context.Context, tx *sql.Tx, prior HRGrantRecord, state string, event hrGrantEvent) error {
	if _, err := tx.ExecContext(ctx, "UPDATE personnel_grant SET state=?,version=version+1 WHERE id=?", state, prior.ID[:]); err != nil {
		return err
	}
	return recordHRGrantChange(ctx, tx, prior, state, event)
}
