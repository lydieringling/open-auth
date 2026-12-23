package application

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/engine"
	"reflect"
	"slices"
	"time"
)

func subset[T comparable](a, b []T) bool {
	for i, k := range a {
		if !slices.Contains(b, k) || slices.Contains(a[:i], k) {
			return false
		}
	}
	return true
}
func validPolicy(ctx context.Context, tx *sql.Tx, r registration, s string, p memberfeed.Policy) error {
	if !subset(p.Subscribe, p.Read) {
		return engine.ErrInput
	}
	if len(p.Read) == 0 {
		if !reflect.DeepEqual(p, memberfeed.Policy{}) {
			return engine.ErrInput
		}
		return nil
	}
	allowed := []string{"display_name", "avatar", "time_zone"}
	if s != memberfeed.ProfileStream && r.sessionPolicy != authenticator.ManagedSessions {
		return authenticator.ErrSessionPolicyUnsupported
	}
	switch s {
	case memberfeed.ProfileStream:
		if len(p.Orgs)+len(p.OrgRoots) > 0 || p.HasHistory() {
			return engine.ErrInput
		}
	case memberfeed.HistoryStream:
		allowed = []string{"membership"}
		if len(p.Orgs)+len(p.OrgRoots) != 0 || !p.HasHistory() {
			return engine.ErrInput
		}
	case memberfeed.HRStream:
		allowed = personnel.Fields
		if len(p.Orgs)+len(p.OrgRoots) == 0 && !p.HasHistory() || p.Purpose == "" || p.Expires == nil || !p.Expires.After(r.now) {
			return engine.ErrInput
		}
		var ok bool
		if err := tx.QueryRowContext(ctx, "SELECT mapping_mode='complete' AND permission='mirror' FROM app_directory WHERE registration_id=?", r.id[:]).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return authenticator.ErrForbidden
		}
		for _, f := range [][]string{p.Read, p.Subscribe} {
			if p.HasHistory() && slices.Contains(f, "employment_status") && !subset([]string{"employment_start", "employment_until"}, f) {
				return engine.ErrInput
			}
		}
	default:
		return engine.ErrInput
	}
	if !subset(p.Read, allowed) || len(p.History) > maxExactOrganizations || len(p.Orgs) > maxExactOrganizations ||
		len(p.OrgRoots) > maxOrganizationRoots || len(p.HistoryRoots) > maxOrganizationRoots ||
		len(p.Orgs) > 0 && len(p.OrgRoots) > 0 || len(p.History) > 0 && len(p.HistoryRoots) > 0 ||
		p.HasHistory() != (p.From != nil) || p.Until != nil && (p.From == nil || !p.Until.After(*p.From)) ||
		s == memberfeed.HRStream && p.From != nil && !p.From.Before(r.now) {
		return engine.ErrInput
	}
	if s != memberfeed.HRStream && (p.Confirmation != uuid.Nil || p.Purpose != "" || p.Expires != nil) {
		return engine.ErrInput
	}
	for _, bound := range []*time.Time{p.From, p.Until, p.Expires} {
		if bound != nil && (bound.Year() < 1000 || bound.Nanosecond()%1000 != 0) {
			return engine.ErrInput
		}
	}
	for _, ids := range [][]uuid.UUID{p.Orgs, p.History, p.OrgRoots, p.HistoryRoots} {
		if !subset(ids, ids) {
			return engine.ErrInput
		}
	}
	return nil
}
func narrowed(p, old memberfeed.Policy, tree SharingTree) bool {
	return old.Expires != nil && p.Expires != nil && !p.Expires.After(*old.Expires) && p.Purpose == old.Purpose && subset(p.Read, old.Read) && subset(p.Subscribe, old.Subscribe) &&
		tree.rulesNarrowed(p, old) &&
		(p.From == nil || old.From != nil && !p.From.Before(*old.From) && (old.Until == nil || p.Until != nil && !p.Until.After(*old.Until)))
}
func configureSharing(ctx context.Context, tx *sql.Tx, r registration, in LifecycleInput, log memberactivity.Log) error {
	op := log.Operation
	for s := range in.Sharing {
		if !slices.Contains(memberfeed.Streams, s) {
			return engine.ErrInput
		}
	}
	for _, s := range memberfeed.Streams {
		pol, supplied := in.Sharing[s]
		flags := s == memberfeed.ProfileStream && (in.SyncDisplay != nil || in.SyncAvatar != nil || in.SyncTimeZone != nil)
		if !supplied && !flags {
			continue
		}
		var old memberfeed.Policy
		var previousAuth uuid.UUID
		var raw []byte
		err := tx.QueryRowContext(ctx, "SELECT policy,authorization FROM stream_policy WHERE registration_id=? AND stream=?", r.id[:], s).Scan(&raw, &previousAuth)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			if err = json.Unmarshal(raw, &old); err != nil {
				return err
			}
		}
		if s == memberfeed.HRStream && old.Expires != nil && !r.now.Before(*old.Expires) {
			if err := expireSharing(ctx, tx, r.id, r.base, previousAuth, old); err != nil {
				return err
			}
			old, previousAuth = memberfeed.Policy{}, uuid.Nil
		}
		if flags {
			var g memberfeed.Grants
			if err = tx.QueryRowContext(ctx, "SELECT sync_display_name,sync_avatar,sync_time_zone FROM app_registration WHERE id=?", r.id[:]).Scan(&g.Display, &g.Avatar, &g.Zone); err != nil {
				return err
			}
			if supplied && (!subset(pol.Read, g.Fields()) || !subset(g.Fields(), pol.Read)) {
				return engine.ErrInput
			}
			if !supplied {
				pol.Read = g.Fields()
				for _, v := range old.Subscribe {
					if slices.Contains(pol.Read, v) {
						pol.Subscribe = append(pol.Subscribe, v)
					}
				}
			}
		}
		if e := validPolicy(ctx, tx, r, s, pol); e != nil {
			return e
		}
		if s == memberfeed.ProfileStream {
			if _, err = tx.ExecContext(ctx, "UPDATE app_registration SET sync_display_name=?,sync_avatar=?,sync_time_zone=? WHERE id=?", slices.Contains(pol.Read, "display_name"), slices.Contains(pol.Read, "avatar"), slices.Contains(pol.Read, "time_zone"), r.id[:]); err != nil {
				return err
			}
		}
		confirm := pol.Confirmation
		pol.Confirmation = uuid.Nil
		if sharingPolicyHash(old) == sharingPolicyHash(pol) {
			continue
		}
		var coverage SharingCoverage
		var tree SharingTree
		if s != memberfeed.ProfileStream && len(pol.Read) > 0 {
			var e error
			tree, e = ReadSharingTree(ctx, tx, r.base, r.id)
			if e != nil {
				return e
			}
			if in.SharingTreeVersion != "" && in.SharingTreeVersion != tree.Revision {
				return authenticator.ErrVersion
			}
			if s == memberfeed.HistoryStream && len(pol.HistoryRoots) > 0 && in.SharingTreeVersion == "" {
				return engine.ErrInput
			}
			coverage, e = tree.coverage(pol, s == memberfeed.HRStream)
			if e != nil {
				return e
			}
			tree.compactRoots(&pol)
			if sharingPolicyHash(old) == sharingPolicyHash(pol) {
				continue
			}
		}
		if s == memberfeed.HRStream && len(pol.Read) > 0 && !narrowed(pol, old, tree) {
			var proof []byte
			var approvedScope string
			err = tx.QueryRowContext(ctx, `SELECT c.policy->'$.grant',COALESCE(c.policy->>'$.scope_version','') FROM personnel_confirmation c JOIN personnel_grant g ON g.id=c.grant_id JOIN account a ON a.id=g.account_id
 WHERE c.id=? AND c.registration_id=? AND CAST(c.policy->>'$.version' AS UNSIGNED)=? AND NOT c.consumed
 AND g.base_id=? AND a.home_base_id=g.base_id AND a.kind='standard' AND NOT EXISTS(SELECT 1 FROM system_admin sa WHERE sa.account_id=a.id) AND g.state='active' AND g.role='lead' AND a.state='active' AND NOT a.frozen
 AND g.valid_from<=UTC_TIMESTAMP(6) AND (g.valid_until IS NULL OR g.valid_until>UTC_TIMESTAMP(6)) FOR UPDATE OF c`, confirm[:], r.id[:], r.version, r.base[:]).Scan(&proof, &approvedScope)
			var approved memberfeed.Policy
			if err != nil || json.Unmarshal(proof, &approved) != nil || sharingPolicyHash(approved) != sharingPolicyHash(pol) ||
				approvedScope == "" && (len(pol.OrgRoots)+len(pol.HistoryRoots) != 0 || len(pol.Orgs) > 64 || len(pol.History) > 64) {
				return authenticator.ErrForbidden
			}
			if approvedScope != "" && approvedScope != coverage.Version {
				return authenticator.ErrVersion
			}
			if _, err = tx.ExecContext(ctx, "UPDATE personnel_confirmation SET consumed=TRUE WHERE id=?", confirm[:]); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM stream_policy WHERE registration_id=? AND stream=?", r.id[:], s); err != nil {
			return err
		}
		var auth uuid.UUID
		if len(pol.Read) > 0 {
			raw, err = json.Marshal(pol)
			if err != nil {
				return err
			}
			auth = uuid.New()
			if _, err = tx.ExecContext(ctx, "INSERT INTO stream_policy VALUES (?,?,?,?)", r.id[:], s, raw, auth[:]); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO stream_progress(registration_id,stream,epoch) VALUES (?,?,?)", r.id[:], s, uuid.Nil[:]); err != nil {
				return err
			}
		}
		if s == memberfeed.HRStream {
			result := "expanded"
			switch {
			case len(old.Read) == 0:
				result = "granted"
			case len(pol.Read) == 0:
				result = "revoked"
			case len(old.Subscribe) > 0 && len(pol.Subscribe) == 0:
				result = "unsubscribed"
			case narrowed(pol, old, tree):
				result = "narrowed"
			}
			details := map[string]any{"before": sharingAudit(old, previousAuth), "after": sharingAudit(pol, auth),
				"confirmation_id": confirm, "change": result, "scope": coverage}
			if err = operation.AuditDetails(ctx, tx, log.Actor, r.base, uuid.Nil, r.id, op, "personnel_sharing_configure", details); err != nil {
				return err
			}
			reference := auth
			if reference == uuid.Nil {
				reference = previousAuth
			}
			if err = NotifyPersonnelSharing(ctx, tx, log, r.id, reference, result); err != nil {
				return err
			}
		} else if s == memberfeed.HistoryStream {
			if err = operation.AuditDetails(ctx, tx, log.Actor, r.base, uuid.Nil, r.id, op, "personnel_sharing_scope",
				map[string]any{"stream": s, "authorization_version": auth, "scope": coverage,
					"org_ids": pol.Orgs, "history_org_ids": pol.History, "org_root_ids": pol.OrgRoots, "history_org_root_ids": pol.HistoryRoots}); err != nil {
				return err
			}
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(COALESCE(safe_details,JSON_OBJECT()),'$.streams',COALESCE((SELECT JSON_OBJECTAGG(stream,BIN_TO_UUID(authorization)) FROM stream_policy WHERE registration_id=?),JSON_OBJECT())) WHERE operation_id=? AND action='registration_configure'`, r.id[:], op[:])
	return err
}

// ValidateHRSharing shares the final configuration constraints with both
// sides of the confirmation exchange. No registration credentials leave this package.
func ValidateHRSharing(ctx context.Context, tx *sql.Tx, base, id uuid.UUID, version uint64, policy *memberfeed.Policy) (string, SharingCoverage, error) {
	var coverage SharingCoverage
	if len(policy.Read) == 0 || policy.Confirmation != uuid.Nil {
		return "", coverage, engine.ErrInput
	}
	var r registration
	r.id = id
	err := tx.QueryRowContext(ctx, `SELECT base_id,name,version,state,session_policy,close_at,UTC_TIMESTAMP(6) FROM app_registration WHERE id=? AND base_id=? FOR SHARE`, id[:], base[:]).Scan(&r.base, &r.name, &r.version, &r.state, &r.sessionPolicy, &r.closeAt, &r.now)
	if err == sql.ErrNoRows {
		return "", coverage, authenticator.ErrVersion
	}
	if err != nil {
		return "", coverage, err
	}
	if r.version != version {
		return "", coverage, authenticator.ErrVersion
	}
	if r.state == "closed" || r.due() {
		return "", coverage, authenticator.ErrTerminal
	}
	if err = validPolicy(ctx, tx, r, memberfeed.HRStream, *policy); err != nil {
		return "", coverage, err
	}
	tree, err := ReadSharingTree(ctx, tx, base, id)
	if err != nil {
		return "", coverage, err
	}
	coverage, err = tree.coverage(*policy, true)
	tree.compactRoots(policy)
	return r.name, coverage, err
}
