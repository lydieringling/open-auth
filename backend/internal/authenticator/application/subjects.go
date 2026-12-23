package application

import (
	"context"
	"database/sql"
	"encoding/json/v2"

	"open-auth/internal/authenticator/entitlement"
)

// Use the same authorized projection for baseline paging and delivery.
// One query per page avoids repeated recursive grant lookups under the registration lock.
func sharedSubjects(ctx context.Context, tx *sql.Tx, r registration, after string, limit int, only []string) ([]string, error) {
	query := entitlement.EffectiveSources + ` SELECT sub.external_subject FROM app_subject sub JOIN account a ON a.id=sub.account_id
 JOIN organization o ON o.id=? WHERE sub.registration_id=? AND sub.first_admitted_at IS NOT NULL AND sub.external_subject>?
 AND a.state='active' AND NOT a.frozen AND o.state='active' AND ` + entitlement.EligibilityPredicate
	args := []any{r.id[:], r.base[:], r.id[:], after}
	if only != nil {
		ids, err := json.Marshal(only)
		if err != nil {
			return nil, err
		}
		query += ` AND sub.external_subject IN (SELECT id FROM JSON_TABLE(?, '$[*]' COLUMNS(id VARCHAR(255) PATH '$')) ids)`
		args = append(args, ids)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY sub.external_subject LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			return nil, err
		}
		result = append(result, sub)
	}
	return result, rows.Err()
}
