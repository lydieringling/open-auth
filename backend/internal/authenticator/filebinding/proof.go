// Package filebinding verifies personnel material provenance and preserves
// associations from proposals written before file bindings were recorded.
package filebinding

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// proposalFile applies to r (the request), f (the file), and v (the exact
// effective revision). Voiding or correcting a contract retains its ID in the
// timeline. A later revision cannot provide evidence for an earlier one.
const proposalFile = `(f.category='contract')=(f.object_id IS NOT NULL)
 AND (f.category<>'contract' OR (
 JSON_CONTAINS(r.proposal->'$.changes', JSON_OBJECT('kind','contract','id',BIN_TO_UUID(f.object_id))) <=> TRUE
 AND (f.revision IS NULL OR JSON_CONTAINS(v.facts, JSON_OBJECT('kind','contract','id',BIN_TO_UUID(f.object_id))) <=> TRUE)))`

const legacyEvidence = `(SELECT 1 FROM audit_entry a
 WHERE a.action='personnel_file_upload' AND a.outcome='success'
 AND a.subject_id=f.person_id AND a.actor_id=f.uploader AND a.scope_org_id=r.base_id
 AND a.safe_details->>'$.file_id'=BIN_TO_UUID(f.id)
 AND a.safe_details->>'$.personnel_request_id'=BIN_TO_UUID(r.id) AND a.safe_details->>'$.category'=f.category LIMIT 1) <=> 1
 AND (f.category<>'contract' OR (SELECT COUNT(*) FROM JSON_TABLE(r.proposal,'$.changes[*]' COLUMNS (
 kind VARCHAR(16) PATH '$.kind')) c WHERE c.kind='contract')=1)`

const effectiveRevision = `IF(r.state='effective' AND r.result_version>0 AND COALESCE(r.proposal->>'$.exclude','false')<>'true',r.result_version,NULL)`

const zeroPerson = `X'00000000000000000000000000000000'`

// Backfill upgrades recoverable legacy requests without extending audit
// retention. Incomplete or ambiguous requests remain visible to verification.
func Backfill(ctx context.Context, db *sql.DB) (updated, remaining int64, err error) {
	result, err := db.ExecContext(ctx, backfillSQL("TRUE"))
	if err != nil {
		return 0, 0, err
	}
	updated, err = result.RowsAffected()
	if err != nil {
		return 0, 0, err
	}
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM personnel_request
 WHERE JSON_LENGTH(proposal,'$.files')>0 AND NOT JSON_CONTAINS_PATH(proposal,'one','$.file_bindings')`).Scan(&remaining)
	return updated, remaining, err
}

// PreserveExpiring runs in the same transaction as audit pruning. Limit the
// backfill to requests touched by expiring upload evidence during maintenance.
func PreserveExpiring(ctx context.Context, tx *sql.Tx, cutoff time.Time) error {
	_, err := tx.ExecContext(ctx, backfillSQL(`(SELECT 1 FROM audit_entry a
 WHERE a.retain_until<=? AND a.action='personnel_file_upload' AND a.outcome='success'
 AND a.subject_id=r.person_id AND a.actor_id=r.applicant AND a.scope_org_id=r.base_id
 AND a.safe_details->>'$.personnel_request_id'=BIN_TO_UUID(r.id) LIMIT 1) <=> 1`), cutoff)
	if err != nil {
		return fmt.Errorf("preserve expiring personnel file bindings: %w", err)
	}
	return nil
}

func backfillSQL(eligible string) string {
	return `WITH proven_links AS (
 SELECT r.id AS request_id, f.id AS file_id, JSON_LENGTH(r.proposal,'$.files') AS total,
 IF(f.object_id IS NULL,JSON_OBJECT('category',f.category),
 JSON_OBJECT('category',f.category,'object_id',BIN_TO_UUID(f.object_id))) AS binding,
 (f.bound AND f.person_id<>` + zeroPerson + ` AND f.uploader=r.applicant AND f.category<>'decision'
 AND (f.revision <=> ` + effectiveRevision + `) AND (f.revision IS NULL OR (v.request_id <=> r.id))
 AND (` + proposalFile + `) AND (` + legacyEvidence + `)) AS proven
 FROM personnel_request r
 JOIN JSON_TABLE(r.proposal,'$.files[*]' COLUMNS (file_id CHAR(36) PATH '$' ERROR ON ERROR)) j
 JOIN personnel_file f ON f.id=UUID_TO_BIN(IF(IS_UUID(j.file_id),j.file_id,NULL)) AND f.request_id=r.id AND f.person_id=r.person_id
 LEFT JOIN personnel_revision v ON v.person_id=r.person_id AND v.version=f.revision
 WHERE NOT JSON_CONTAINS_PATH(r.proposal,'one','$.file_bindings') AND (` + eligible + `)
), snapshots AS (
 SELECT request_id, JSON_OBJECTAGG(BIN_TO_UUID(file_id),binding) AS bindings
 FROM proven_links GROUP BY request_id
 HAVING MIN(COALESCE(proven,FALSE))=TRUE AND COUNT(*)=MAX(total) AND COUNT(DISTINCT file_id)=MAX(total)
)
UPDATE personnel_request r JOIN snapshots s ON s.request_id=r.id
 SET r.proposal=JSON_SET(r.proposal,'$.file_bindings',s.bindings)
 WHERE NOT JSON_CONTAINS_PATH(r.proposal,'one','$.file_bindings')`
}
