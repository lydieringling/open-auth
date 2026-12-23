package memberfeed

import (
	"context"
	"database/sql"
	"encoding/json/v2"

	"github.com/google/uuid"
)

func (p Policy) HasHistory() bool {
	return len(p.History)+len(p.HistoryRoots) != 0
}

func HistoryOrganizations(ctx context.Context, tx *sql.Tx, p Policy) ([]uuid.UUID, error) {
	return ResolveOrganizations(ctx, tx, p.History, p.HistoryRoots)
}

// ResolveOrganizations preserves exact grants and expands only explicitly selected roots.
// Inactive organizations remain available for historical projection.
func ResolveOrganizations(ctx context.Context, tx *sql.Tx, exact, roots []uuid.UUID) ([]uuid.UUID, error) {
	if len(roots) == 0 {
		return exact, nil
	}
	raw, err := json.Marshal(roots)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE covered(id) AS (
 SELECT UUID_TO_BIN(root_id) FROM JSON_TABLE(?, '$[*]' COLUMNS(root_id CHAR(36) PATH '$')) r
 UNION DISTINCT SELECT o.id FROM organization o JOIN covered t ON o.parent_id=t.id WHERE o.state<>'draft')
 SELECT id FROM covered ORDER BY id`, raw)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ResolvePersonnelOrganizations can be reused for all projections in a single
// transaction. The returned policy is for projection only.
func ResolvePersonnelOrganizations(ctx context.Context, tx *sql.Tx, p Policy) (Policy, error) {
	var err error
	p.Orgs, err = ResolveOrganizations(ctx, tx, p.Orgs, p.OrgRoots)
	if err != nil {
		return p, err
	}
	p.History, err = HistoryOrganizations(ctx, tx, p)
	p.OrgRoots, p.HistoryRoots = nil, nil
	return p, err
}
