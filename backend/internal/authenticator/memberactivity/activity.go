// Package memberactivity records the recipient-safe facts of a committed operation.
package memberactivity

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/dbx"
)

type Change struct {
	Reference    uuid.UUID  `json:"reference_id,omitzero"`
	Category     string     `json:"category"`
	Action       string     `json:"action"`
	Result       string     `json:"result"`
	Label        string     `json:"label,omitempty"`
	Registration uuid.UUID  `json:"registration_id,omitzero"`
	Decision     string     `json:"decision,omitempty"`
	Side         string     `json:"side,omitempty"`
	Before       *string    `json:"before,omitempty"`
	After        *string    `json:"after,omitempty"`
	Fields       []string   `json:"fields,omitempty"`
	EffectiveAt  *time.Time `json:"effective_at,omitempty"`
	AppliedAt    *time.Time `json:"applied_at,omitempty"`
}

// Log joins the facts for each recipient under one operation. Silent operations
// still appear in personal audit, and approval results use the existing inbox.
type Log struct {
	Operation, Actor, Org, Approval uuid.UUID
	Silent                          bool
	NotifyActor                     bool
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
		dbx.NullableID(l.Approval), changes, !l.Silent && (l.Actor != recipient || l.NotifyActor))
	return err
}

func Text(value string) *string { return &value }

// Decode retains the historical audit event but never serves retired
// personnel values through the general inbox or personal audit endpoints.
func Decode(raw []byte, changes *[]Change) error {
	if err := json.Unmarshal(raw, changes); err != nil {
		return err
	}
	for i, c := range *changes {
		switch c.Action {
		case "change_hire_date", "membership_position", "profile_employee_number", "restore_hire_date":
			(*changes)[i].Before = nil
			(*changes)[i].After = nil
			(*changes)[i].Label = ""
		}
	}
	return nil
}
