package platform

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type RosterVisibility struct {
	Open    *bool  `json:"roster_open"`
	Version uint64 `json:"expected_version,string"`
	Reason  string `json:"reason"`
}

func (p *Service) SetRosterVisibility(ctx context.Context, a session.Actor, id uuid.UUID, key string, in RosterVisibility) (operation.Result, error) {
	if id == uuid.Nil || in.Open == nil || in.Version == 0 || !operation.ValidReason(in.Reason) {
		return operation.Result{}, engine.ErrInput
	}
	const action = "organization_roster_visibility"
	var target organization.Organization
	return p.Operations.RunChecked(ctx, a.ID.String(), action, key, struct {
		ID uuid.UUID
		RosterVisibility
	}{id, in}, func(ctx context.Context, tx *sql.Tx) error {
		dbx.RequestAudit(ctx).ScopeOrg = id
		var err error
		target, _, err = organization.Lock(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := session.LockActor(ctx, tx, a); err != nil {
			return err
		}
		_, err = organization.RequireDuty(ctx, tx, a, id)
		return err
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		if target.Version != in.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		if _, err := tx.ExecContext(ctx, "UPDATE organization SET roster_open=?,version=version+1 WHERE id=?", *in.Open, id[:]); err != nil {
			return operation.Result{}, err
		}
		if err := operation.Audit(ctx, tx, a.ID, id, uuid.Nil, uuid.Nil, op, action, in.Reason); err != nil {
			return operation.Result{}, err
		}
		_, err := tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(safe_details,'$.roster_open',CAST(? AS JSON))
			WHERE operation_id=? AND action=?`, strconv.FormatBool(*in.Open), op[:], action)
		return operation.Result{ID: id, State: "completed", Version: strconv.FormatUint(target.Version+1, 10)}, err
	})
}

type OpenRosterMember struct {
	AvatarPreview
	Display string `json:"display_name"`
}

func (p *Service) OpenRoster(ctx context.Context, a session.Actor, id uuid.UUID, cursor string) (Page[OpenRosterMember], error) {
	var out Page[OpenRosterMember]
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	target, base, err := organization.Lock(ctx, tx, id, true)
	if err != nil {
		return out, err
	}
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	dbx.RequestAudit(ctx).ScopeOrg = id
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT o.roster_open AND a.home_base_id<=>? AND EXISTS(
		SELECT 1 FROM membership m JOIN organization g ON g.id=m.org_id WHERE m.account_id=a.id
		AND m.live_slot=1 AND m.started_at<=UTC_TIMESTAMP(6) AND g.state='active')
		FROM organization o JOIN account a ON a.id=? WHERE o.id=?`, base[:], a.ID[:], id[:]).Scan(&allowed)
	if err != nil {
		return out, err
	}
	if !allowed {
		return out, authenticator.ErrForbidden
	}
	scope := "open-roster/" + a.ID.String() + "/" + id.String() + "/" + strconv.FormatUint(target.Version, 10)
	anchor, err := p.parsePageCursor(scope, cursor)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.account_id,a.display_name,v.blob_id FROM membership m JOIN account a ON a.id=m.account_id
		LEFT JOIN avatar v ON v.account_id=a.id
		WHERE m.org_id=? AND m.live_slot=1 AND m.started_at<=UTC_TIMESTAMP(6) AND m.account_id>?
		ORDER BY m.account_id LIMIT ?`, id[:], anchor.After[:], pageSize+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Data = []OpenRosterMember{}
	for rows.Next() {
		var member OpenRosterMember
		if err := rows.Scan(&member.avatarAccount, &member.Display, &member.avatarBlob); err != nil {
			return out, err
		}
		if len(out.Data) == pageSize {
			out.Next, err = p.sealPageCursor(scope, anchor)
			if err != nil {
				return out, err
			}
			break
		}
		anchor.After = member.avatarAccount
		out.Data = append(out.Data, member)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := dbx.AuditRead(ctx, tx, a.ID, id, a.ID, uuid.Nil, "open_roster_query"); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	p.loadAvatars(ctx, len(out.Data), func(i int) *AvatarPreview { return &out.Data[i].AvatarPreview })
	return out, nil
}
