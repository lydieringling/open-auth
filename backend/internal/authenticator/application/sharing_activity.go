package application

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/dbx"
)

// NotifyPersonnelSharing reaches the system registration managers and the
// base's current personnel leads who can confirm this registration's access.
func NotifyPersonnelSharing(ctx context.Context, tx *sql.Tx, l memberactivity.Log, registration, reference uuid.UUID, result string) error {
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM app_registration WHERE id=? AND base_id=?", registration[:], l.Org[:]).Scan(&name); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id FROM system_admin s JOIN account a ON a.id=s.account_id
 WHERE a.state='active' AND NOT a.frozen
 UNION SELECT a.id FROM personnel_grant g JOIN account a ON a.id=g.account_id JOIN organization b ON b.id=g.base_id
 WHERE g.base_id=? AND b.state='active' AND a.home_base_id=g.base_id AND a.kind='standard' AND a.state='active' AND NOT a.frozen
 AND g.role='lead' AND g.state='active' AND g.valid_from<=UTC_TIMESTAMP(6)
 AND (g.valid_until IS NULL OR g.valid_until>UTC_TIMESTAMP(6))
 AND JSON_EXTRACT(g.scope,'$.org_id') IS NULL AND JSON_CONTAINS(g.scope,JSON_QUOTE('confirm'),'$.fields')
 ORDER BY 1`, l.Org[:])
	if err != nil {
		return err
	}
	defer rows.Close()
	var recipients []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return err
		}
		recipients = append(recipients, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	l.NotifyActor = true
	for _, id := range recipients {
		if err = l.Record(ctx, tx, id, memberactivity.Change{Category: "personnel", Action: "personnel_sharing",
			Result: result, Registration: registration, Reference: reference, Label: name}); err != nil {
			return err
		}
	}
	return nil
}

func streamPolicyScope(p memberfeed.Policy) map[string]any {
	return map[string]any{
		"org_ids": p.Orgs, "history_org_ids": p.History,
		"org_root_ids": p.OrgRoots, "history_org_root_ids": p.HistoryRoots,
		"from": p.From, "until": p.Until, "expires_at": p.Expires,
	}
}

func sharingAudit(p memberfeed.Policy, authorization uuid.UUID) map[string]any {
	return map[string]any{"read": p.Read, "subscribe": p.Subscribe, "authorization": authorization, "range_policy": streamPolicyScope(p)}
}

func expireSharing(ctx context.Context, tx *sql.Tx, id, base, authorization uuid.UUID, policy memberfeed.Policy) error {
	// Retire the authorization itself. Its progress, events and replica keys
	// cascade, including grants which never started a subscription.
	if _, err := tx.ExecContext(ctx, "DELETE FROM stream_policy WHERE registration_id=? AND stream='personnel' AND authorization=?", id[:], authorization[:]); err != nil {
		return err
	}
	const action = "personnel_sharing_expire"
	// Older releases reset started streams on expiry and kept their policy.
	var recorded bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_entry WHERE registration_id=? AND action=?
 AND safe_details->>'$.authorization'=? AND outcome='success')`, id[:], action, authorization.String()).Scan(&recorded); err != nil || recorded {
		return err
	}
	op := uuid.New()
	if err := operation.RecordSystem(ctx, tx, action, operation.Result{ID: id, Operation: op, State: "expired"}); err != nil {
		return err
	}
	if err := operation.AuditDetails(ctx, tx, uuid.Nil, base, uuid.Nil, id, op, action, sharingAudit(policy, authorization)); err != nil {
		return err
	}
	return NotifyPersonnelSharing(ctx, tx, memberactivity.Log{Operation: op, Org: base}, id, authorization, "expired")
}

// ExpirePersonnelSharing also clears idle streams, which may never receive
// a status request or another source write after their policy expires.
func (p *Service) ExpirePersonnelSharing(ctx context.Context) (bool, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT s.registration_id,s.policy FROM stream_policy s
 WHERE s.stream='personnel'
 AND LEFT(s.policy->>'$.expires_at',10)<=DATE_FORMAT(UTC_DATE()+INTERVAL 1 DAY,'%Y-%m-%d') ORDER BY s.registration_id`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var id uuid.UUID
	var pending bool
	for rows.Next() {
		var raw []byte
		var policy memberfeed.Policy
		if err = rows.Scan(&id, &raw); err != nil {
			return false, err
		}
		if err = json.Unmarshal(raw, &policy); err != nil {
			return false, err
		}
		if policy.Expires != nil && !time.Now().Before(*policy.Expires) {
			pending = true
			break
		}
	}
	if err = rows.Err(); err != nil || !pending {
		return false, err
	}
	rows.Close()
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	r, err := lockRegistration(ctx, tx, id)
	if err != nil {
		return false, err
	}
	var raw []byte
	var auth uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT s.policy,s.authorization FROM stream_policy s
 WHERE s.registration_id=? AND s.stream='personnel' FOR UPDATE`, id[:]).Scan(&raw, &auth)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var policy memberfeed.Policy
	if err = json.Unmarshal(raw, &policy); err != nil {
		return false, err
	}
	if policy.Expires == nil || r.now.Before(*policy.Expires) {
		return false, nil
	}
	if err = expireSharing(ctx, tx, r.id, r.base, auth, policy); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
