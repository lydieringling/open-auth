package directory

import (
	"context"
	"database/sql"
	"encoding/json/v2"

	"github.com/google/uuid"
	"open-auth/appdirectory"
)

type SnapshotItem = appdirectory.SnapshotItem

const scope = `WITH RECURSIVE scoped (id) AS (
	SELECT o.id FROM JSON_TABLE(?, '$[*]' COLUMNS (root CHAR(36) PATH '$')) roots
	JOIN organization o ON o.id=UUID_TO_BIN(roots.root)
	UNION DISTINCT SELECT o.id FROM organization o JOIN scoped p ON p.id=o.parent_id
) `

const members = `SELECT m.account_id FROM scoped s JOIN organization o ON o.id=s.id AND o.state='active'
	JOIN membership m ON m.org_id=s.id AND m.live_slot=1`

const duties = `SELECT d.account_id FROM scoped s JOIN organization o ON o.id=s.id AND o.state='active'
	JOIN admin_duty d ON d.org_id=s.id AND d.live_slot=1`

const standard = `a.kind='standard' AND NOT EXISTS(SELECT 1 FROM system_admin sa WHERE sa.account_id=a.id)`

func Lookup(ctx context.Context, tx *sql.Tx, roots []uuid.UUID, positions, hireDate bool, identity appdirectory.Identity) (appdirectory.PersonStatus, error) {
	out := appdirectory.PersonStatus{Identity: identity}
	rootJSON, err := json.Marshal(roots)
	if err != nil {
		return out, err
	}
	out.HireDate.Present = hireDate
	err = tx.QueryRowContext(ctx, scope+`SELECT a.id,a.state,a.frozen,IF(?,CAST(a.hire_date AS CHAR),NULL) FROM engine_subject e JOIN account a ON a.id=e.account_id
		WHERE e.issuer=? AND e.subject=? AND `+standard+` AND EXISTS(SELECT 1 FROM membership m
		JOIN scoped s ON s.id=m.org_id JOIN organization o ON o.id=s.id AND o.state='active'
		WHERE m.account_id=a.id AND m.live_slot=1)`, rootJSON, hireDate, identity.Issuer, identity.Subject).
		Scan(&out.PersonID, &out.State, &out.Frozen, &out.HireDate.Value)
	if err != nil || !positions {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, scope+`SELECT r.id,r.org_id,r.started_at,`+positionColumns+`
		FROM scoped s JOIN organization o ON o.id=s.id AND o.state='active'
		JOIN membership r ON r.org_id=s.id AND r.live_slot=1 `+positionJoins+` WHERE r.account_id=? ORDER BY r.id`, rootJSON, out.PersonID[:])
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		value := Relation{Kind: "membership"}
		var metadata relationMetadata
		if err := rows.Scan(&value.ID, &value.Organization, &metadata.from, &metadata.positionFrom,
			&metadata.code, &metadata.name, &metadata.version); err != nil {
			return out, err
		}
		metadata.apply(&value, true)
		out.Relations = append(out.Relations, value)
	}
	return out, rows.Err()
}

const SnapshotPageSize = 100

type snapshotRead struct {
	query string
	scan  func(*sql.Rows) (uuid.UUID, SnapshotItem, error)
}

// Snapshot reads each page from the caller's single consistent source view.
func Snapshot(ctx context.Context, tx *sql.Tx, roots []uuid.UUID, includeDuties, includePositions, hireDate bool, write func([]SnapshotItem) error) error {
	rootJSON, err := json.Marshal(roots)
	if err != nil {
		return err
	}
	people := members
	if includeDuties {
		people += ` UNION ` + duties
	}
	dateColumn := "NULL"
	if hireDate {
		dateColumn = "CAST(a.hire_date AS CHAR)"
	}
	reads := []snapshotRead{
		{`SELECT o.id,p.id,o.kind,o.name,o.state FROM scoped s JOIN organization o ON o.id=s.id
			LEFT JOIN scoped p ON p.id=o.parent_id WHERE o.id>? ORDER BY o.id`, scanOrganization},
		{`SELECT a.id,e.issuer,e.subject,a.display_name,a.state,a.frozen,` + dateColumn + ` FROM account a
			JOIN engine_subject e ON e.account_id=a.id WHERE a.id>? AND ` + standard + ` AND a.id IN (` + people + `) ORDER BY a.id`,
			func(rows *sql.Rows) (uuid.UUID, SnapshotItem, error) { return scanPerson(rows, hireDate) }},
		snapshotRelations("membership", "membership", includePositions),
	}
	if includeDuties {
		reads = append(reads, snapshotRelations("admin_duty", "duty", false))
	}
	page := make([]SnapshotItem, 0, SnapshotPageSize)
	for _, read := range reads {
		var after uuid.UUID
		for {
			limit := SnapshotPageSize - len(page)
			rows, err := tx.QueryContext(ctx, scope+read.query+` LIMIT ?`, rootJSON, after[:], limit)
			if err != nil {
				return err
			}
			n := 0
			for rows.Next() {
				id, item, err := read.scan(rows)
				if err != nil {
					rows.Close()
					return err
				}
				after, n = id, n+1
				page = append(page, item)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			if len(page) == SnapshotPageSize {
				if err := write(page); err != nil {
					return err
				}
				page = page[:0]
			}
			if n != limit {
				break
			}
		}
	}
	if len(page) > 0 {
		return write(page)
	}
	return nil
}

func scanOrganization(rows *sql.Rows) (uuid.UUID, SnapshotItem, error) {
	var value Organization
	var parent uuid.UUID
	err := rows.Scan(&value.ID, &parent, &value.Kind, &value.Name, &value.State)
	if parent != uuid.Nil {
		value.Parent = &parent
	}
	return value.ID, SnapshotItem{Organization: &value}, err
}

func scanPerson(rows *sql.Rows, hireDate bool) (uuid.UUID, SnapshotItem, error) {
	var value Person
	value.HireDate.Present = hireDate
	err := rows.Scan(&value.PersonID, &value.Issuer, &value.Subject, &value.DisplayName, &value.State, &value.Frozen, &value.HireDate.Value)
	return value.PersonID, SnapshotItem{Person: &value}, err
}

func snapshotRelations(table, kind string, positions bool) snapshotRead {
	columns, joins := "NULL,NULL,NULL,NULL", ""
	if positions {
		columns, joins = positionColumns, positionJoins
	}
	return snapshotRead{`SELECT r.id,r.org_id,ej.issuer,ej.subject,r.started_at,` + columns + ` FROM scoped s JOIN organization o ON o.id=s.id AND o.state='active'
		JOIN ` + table + ` r ON r.org_id=s.id AND r.live_slot=1 JOIN account a ON a.id=r.account_id
		JOIN engine_subject ej ON ej.account_id=a.id ` + joins + ` WHERE r.id>? AND ` + standard + ` ORDER BY r.id`,
		func(rows *sql.Rows) (uuid.UUID, SnapshotItem, error) {
			value := appdirectory.SnapshotRelation{Relation: Relation{Kind: kind}}
			var metadata relationMetadata
			err := rows.Scan(&value.ID, &value.Organization, &value.Issuer, &value.Subject, &metadata.from, &metadata.positionFrom,
				&metadata.code, &metadata.name, &metadata.version)
			metadata.apply(&value.Relation, positions)
			return value.ID, SnapshotItem{Relation: &value}, err
		}}
}
