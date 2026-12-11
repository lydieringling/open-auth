package directory

import (
	"database/sql"

	"open-auth/appdirectory"
)

const positionColumns = "x.valid_from,e.code,e.name,e.version"
const positionJoins = `LEFT JOIN position_assignment x ON x.membership_id=r.id AND x.live_slot=1
	LEFT JOIN position_entry e ON e.id=x.position_id`

type relationMetadata struct {
	from, positionFrom sql.NullTime
	code, name         sql.NullString
	version            sql.Null[uint64]
}

func (m *relationMetadata) apply(r *Relation, positions bool) {
	r.ValidFrom = m.from.Time
	if positions && m.code.Valid {
		r.Position = &appdirectory.Position{Code: m.code.String, Name: m.name.String, ValidFrom: m.positionFrom.Time, Version: m.version.V}
	}
}
