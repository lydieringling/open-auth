// Package memberactivity records the recipient-safe facts of a committed operation.
package memberactivity

import (
	"context"
	"database/sql"
	"encoding/json/v2"

	"github.com/google/uuid"
	"open-auth/internal/dbx"
)

type Change struct {
	Category     string    `json:"category"`
	Action       string    `json:"action"`
	Result       string    `json:"result"`
	Label        string    `json:"label,omitempty"`
	Registration uuid.UUID `json:"registration_id,omitzero"`
	Decision     string    `json:"decision,omitempty"`
	Side         string    `json:"side,omitempty"`
	Before       *string   `json:"before,omitempty"`
	After        *string   `json:"after,omitempty"`
}

// Log joins the facts for each recipient under one operation. Silent operations
// still appear in personal audit, and approval results use the existing inbox.
type Log struct {
	Operation, Actor, Org, Approval uuid.UUID
	Silent                          bool
}

func (l Log) Record(ctx context.Context, tx *sql.Tx, recipient uuid.UUID, change Change) error {
	if recipient == uuid.Nil {
		return nil
	}
	changes, err := json.Marshal([]Change{change})
	if err != nil {
		return err
	}
	id := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO member_activity
		(id,operation_id,recipient_id,actor_id,actor_name,acting_org_id,acting_org_name,approval_id,changes,occurred_at,retain_until,next_attempt_at)
		VALUES (?,?,?,?,(SELECT display_name FROM account WHERE id=?),?,(SELECT name FROM organization WHERE id=?),?,
			?,UTC_TIMESTAMP(6),TIMESTAMPADD(DAY,365,UTC_TIMESTAMP(6)),IF(?,UTC_TIMESTAMP(6),NULL)) AS incoming
		ON DUPLICATE KEY UPDATE changes=IF(JSON_CONTAINS(member_activity.changes,incoming.changes),member_activity.changes,
			JSON_MERGE_PRESERVE(member_activity.changes,incoming.changes)),
			approval_id=COALESCE(incoming.approval_id,member_activity.approval_id),
			next_attempt_at=COALESCE(member_activity.next_attempt_at,incoming.next_attempt_at)`,
		id[:], l.Operation[:], recipient[:], dbx.NullableID(l.Actor), dbx.NullableID(l.Actor), dbx.NullableID(l.Org), dbx.NullableID(l.Org),
		dbx.NullableID(l.Approval), changes, !l.Silent && l.Actor != recipient)
	return err
}

func Text(value string) *string { return &value }
