package platform

import (
	"context"

	"net/url"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type MemberAuditFilter struct {
	Category, Cursor string
	From, To         time.Time
	Limit            int
}

type MemberAuditEntry struct {
	ID        uuid.UUID               `json:"id"`
	At        time.Time               `json:"occurred_at"`
	Actor     *uuid.UUID              `json:"actor_id,omitempty"`
	ActorName *string                 `json:"actor_name,omitempty"`
	Org       *uuid.UUID              `json:"acting_org_id,omitempty"`
	OrgName   *string                 `json:"acting_org_name,omitempty"`
	Approval  *uuid.UUID              `json:"approval_id,omitempty"`
	Changes   []memberactivity.Change `json:"changes"`
}

const memberAuditRead = `SELECT id,occurred_at,actor_id,actor_name,acting_org_id,acting_org_name,approval_id,changes
	FROM member_activity WHERE recipient_id=? AND retain_until>UTC_TIMESTAMP(6)
	AND (changes->>'$[0].action' NOT IN ` + hrTaskActions + ` OR JSON_CONTAINS(CAST(? AS JSON), JSON_QUOTE(BIN_TO_UUID(id))))`

func scanMemberAudit(row interface{ Scan(...any) error }) (MemberAuditEntry, error) {
	var e MemberAuditEntry
	var changes []byte
	if err := row.Scan(&e.ID, &e.At, &e.Actor, &e.ActorName, &e.Org, &e.OrgName, &e.Approval, &changes); err != nil {
		return e, operation.DomainError(err)
	}
	return e, memberactivity.Decode(changes, &e.Changes)
}

func (p *Service) MemberAuditPage(ctx context.Context, a session.Actor, f MemberAuditFilter) (Page[MemberAuditEntry], error) {
	page := Page[MemberAuditEntry]{Data: []MemberAuditEntry{}}
	if f.Limit == 0 {
		f.Limit = pageSize
	}
	if !enumFilter(f.Category, "identity", "credential", "organization", "permission", "approval", "status", "personnel") || f.Limit < 1 || f.Limit > 100 ||
		(!f.From.IsZero() && !f.To.IsZero() && f.From.After(f.To)) {
		return page, engine.ErrInput
	}
	values := url.Values{"category": {f.Category}, "from": {f.From.UTC().Format(time.RFC3339Nano)}, "to": {f.To.UTC().Format(time.RFC3339Nano)}}
	scope := "member-audit/" + a.ID.String() + "?" + values.Encode()
	anchor, err := p.parsePageCursor(scope, f.Cursor)
	if err != nil {
		return page, err
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return page, err
	}
	tasks, err := hrTaskFilter(ctx, tx, a.ID, uuid.Nil)
	if err != nil {
		return page, err
	}
	query := memberAuditRead
	args := []any{a.ID[:], tasks}
	if f.Category != "" {
		query += ` AND JSON_CONTAINS(changes,JSON_OBJECT('category',?))`
		args = append(args, f.Category)
	}
	if !f.From.IsZero() {
		query += " AND occurred_at>=?"
		args = append(args, f.From.UTC())
	}
	if !f.To.IsZero() {
		query += " AND occurred_at<=?"
		args = append(args, f.To.UTC())
	}
	if anchor.After != uuid.Nil {
		query += " AND (occurred_at<? OR (occurred_at=? AND id>?))"
		args = append(args, anchor.At, anchor.At, anchor.After[:])
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY occurred_at DESC,id LIMIT ?", append(args, f.Limit+1)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := scanMemberAudit(rows)
		if err != nil {
			return page, err
		}
		page.Data = append(page.Data, entry)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Data) > f.Limit {
		page.Data = page.Data[:f.Limit]
		last := page.Data[f.Limit-1]
		anchor.At, anchor.After = last.At, last.ID
		page.Next, err = p.sealPageCursor(scope, anchor)
		if err != nil {
			return page, err
		}
	}
	if err := dbx.AuditRead(ctx, tx, a.ID, uuid.Nil, a.ID, uuid.Nil, "member_audit_page"); err != nil {
		return page, err
	}
	return page, tx.Commit()
}

func (p *Service) MemberAudit(ctx context.Context, a session.Actor, id uuid.UUID) (MemberAuditEntry, error) {
	var out MemberAuditEntry
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	tasks, err := hrTaskFilter(ctx, tx, a.ID, id)
	if err != nil {
		return out, err
	}
	out, err = scanMemberAudit(tx.QueryRowContext(ctx, memberAuditRead+" AND id=?", a.ID[:], tasks, id[:]))
	if err != nil {
		return out, err
	}
	if err := dbx.AuditRead(ctx, tx, a.ID, uuid.Nil, a.ID, uuid.Nil, "member_audit_detail"); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
