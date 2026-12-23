package filebinding

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Verify checks both directions before unindexed documents can be treated as
// orphans. Every effective contract attachment must exist in its own revision.
func Verify(ctx context.Context, db *sql.DB) error {
	var id, layer string
	err := db.QueryRowContext(ctx, `WITH file_links AS (
 SELECT r.id AS request_id, UUID_TO_BIN(j.file_id) AS file_id, FALSE AS is_decision
 FROM personnel_request r JOIN JSON_TABLE(r.proposal, '$.files[*]' COLUMNS (file_id CHAR(36) PATH '$' ERROR ON ERROR)) j
 UNION ALL
 SELECT r.id, UUID_TO_BIN(j.file_id), TRUE
 FROM personnel_request r JOIN JSON_TABLE(r.decision, '$.files[*]' COLUMNS (file_id CHAR(36) PATH '$' ERROR ON ERROR)) j
), request_revisions AS (
 SELECT r.id,r.person_id,r.applicant,r.reviewer,`+effectiveRevision+` AS revision
 FROM personnel_request r
)
SELECT COALESCE(BIN_TO_UUID(l.file_id), BIN_TO_UUID(l.request_id)), 'request/decision'
 FROM file_links l JOIN request_revisions r ON r.id=l.request_id
 LEFT JOIN personnel_file f ON f.id=l.file_id
 LEFT JOIN personnel_revision v ON v.person_id=r.person_id AND v.version=r.revision
 WHERE f.id IS NULL OR NOT (f.bound <=> TRUE) OR f.request_id<>r.id OR f.person_id<>r.person_id OR f.person_id=`+zeroPerson+`
 OR NOT (f.uploader <=> IF(l.is_decision,r.reviewer,r.applicant)) OR (f.category='decision')<>l.is_decision
 OR (l.is_decision AND f.object_id IS NOT NULL)
 OR NOT (f.revision <=> r.revision) OR (r.revision IS NOT NULL AND NOT (v.request_id <=> r.id))
UNION ALL
 SELECT BIN_TO_UUID(f.id), 'proposal file purpose/contract revision'
 FROM file_links l JOIN personnel_request r ON r.id=l.request_id JOIN personnel_file f ON f.id=l.file_id
 LEFT JOIN personnel_revision v ON v.person_id=r.person_id AND v.version=f.revision
 WHERE NOT l.is_decision AND (NOT (`+proposalFile+`) OR CASE
 WHEN JSON_CONTAINS_PATH(r.proposal,'one','$.file_bindings') THEN
 NOT (JSON_UNQUOTE(JSON_EXTRACT(r.proposal,CONCAT('$.file_bindings."',BIN_TO_UUID(f.id),'".category'))) <=> f.category)
 OR NOT (JSON_UNQUOTE(JSON_EXTRACT(r.proposal,CONCAT('$.file_bindings."',BIN_TO_UUID(f.id),'".object_id'))) <=> BIN_TO_UUID(f.object_id))
 ELSE NOT (`+legacyEvidence+`) END)
UNION ALL
 SELECT BIN_TO_UUID(f.id), 'metadata' FROM personnel_file f
 LEFT JOIN file_links l ON l.file_id=f.id AND l.request_id=f.request_id AND l.is_decision=(f.category='decision')
 WHERE (f.bound OR f.revision IS NOT NULL) AND l.file_id IS NULL
UNION ALL
 SELECT BIN_TO_UUID(v.request_id), 'revision' FROM personnel_revision v
 LEFT JOIN request_revisions r ON r.id=v.request_id AND r.person_id=v.person_id AND r.revision=v.version
 WHERE v.request_id IS NOT NULL AND r.id IS NULL
LIMIT 1`).Scan(&id, &layer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("verify personnel file links: %w", err)
	}
	return fmt.Errorf("personnel file link %s inconsistent at %s", id, layer)
}
