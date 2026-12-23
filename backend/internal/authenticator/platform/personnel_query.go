package platform

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type HRQuery struct {
	Draft string `json:"draft,omitempty"`
	HRContext
	Registration uuid.UUID  `json:"registration_id,omitzero"`
	View         string     `json:"view"`
	Person       uuid.UUID  `json:"person_id,omitzero"`
	Request      uuid.UUID  `json:"request_id,omitzero"`
	File         uuid.UUID  `json:"file_id,omitzero"`
	Revision     uint64     `json:"revision,string"`
	At           *time.Time `json:"as_of,omitempty"`
	From         string     `json:"from"`
	To           string     `json:"to"`
	Search       string     `json:"search"`
	State        string     `json:"state"`
	Cursor       string     `json:"cursor"`
}
type HRRelation struct {
	ID    uuid.UUID `json:"membership_id"`
	Org   uuid.UUID `json:"org_id"`
	Name  string    `json:"name"`
	Start time.Time `json:"started_at"`
}
type HRPerson struct {
	Source    uuid.UUID                  `json:"source_request_id,omitzero"`
	Relations []HRRelation               `json:"relations,omitempty"`
	ID        uuid.UUID                  `json:"person_id"`
	Name      string                     `json:"name"`
	Version   uint64                     `json:"version,string"`
	Facts     personnel.Timeline         `json:"facts"`
	Fields    map[string]personnel.Field `json:"fields"`
	State     string                     `json:"state"`
}
type HRWorkspace struct {
	Base   uuid.UUID   `json:"base_id"`
	Grants []HRGrant   `json:"grants"`
	Duties []HRContext `json:"duties"`
}

func (p *Service) PersonnelWorkspace(ctx context.Context, a session.Actor) (HRWorkspace, error) {
	var out HRWorkspace
	if a.System || a.CrossBase {
		return out, authenticator.ErrForbidden
	}
	tx, e := dbx.Begin(ctx, p.db)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = session.LockActor(ctx, tx, a); e != nil {
		return out, e
	}
	if e = tx.QueryRowContext(ctx, "SELECT home_base_id FROM account WHERE id=?", a.ID[:]).Scan(&out.Base); e != nil {
		return out, e
	}
	out.Grants, e = hrGrants(ctx, tx, " AND g.account_id=?", a.ID[:])
	if e != nil {
		return out, e
	}
	rows, e := tx.QueryContext(ctx, "SELECT d.id,d.org_id FROM admin_duty d JOIN organization o ON o.id=d.org_id WHERE d.account_id=? AND d.live_slot=1 AND o.state='active'", a.ID[:])
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		c := HRContext{Base: out.Base}
		if e = rows.Scan(&c.Duty, &c.Org); e != nil {
			return out, e
		}
		out.Duties = append(out.Duties, c)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (p *Service) PreviewHR(ctx context.Context, a session.Actor, in Proposal) (Preview, error) {
	var out Preview
	audit := collectHRAudit(ctx, a, HRQuery{View: "preview", Base: in.Base, Person: in.Person, Grant: in.Grant, Duty: in.Duty, Request: in.ID})
	if !validFileSet(in.Files) {
		return out, engine.ErrInput
	}
	audit.SafeDetails["required_fields"] = in.required()
	tx, e := dbx.Begin(ctx, p.db)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if e = lockHR(ctx, tx, a, in.Base, in.Person); e != nil {
		return out, e
	}
	if e = in.authorized(ctx, tx, a.ID, in.Grant, false); e != nil {
		return out, e
	}
	out, e = previewHR(ctx, tx, in, true)
	if len(out.Warnings) > 0 {
		var g HRGrant
		if in.Duty == uuid.Nil {
			var err error
			g, err = hrGrant(ctx, tx, in.Grant, a.ID, in.Base)
			if err != nil {
				return Preview{}, err
			}
		}
		out.scopeWarnings(ctx, tx, g)
	}
	if e != nil {
		return out, e
	}
	if e = dbx.AuditReadDetails(ctx, tx, a.ID, in.Base, in.Person, uuid.Nil, "personnel_preview", audit.SafeDetails); e != nil {
		return out, e
	}
	return out, tx.Commit()
}

func (p *Service) QueryHR(ctx context.Context, a session.Actor, q HRQuery) (any, error) {
	if q.View == "download" {
		q.View = "files"
	}
	return p.queryHR(ctx, a, q)
}

func (p *Service) queryHR(ctx context.Context, a session.Actor, q HRQuery) (any, error) {
	audit := collectHRAudit(ctx, a, q)
	tx, e := dbx.Begin(ctx, p.db)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if a.System && q.View == "sharing_tree" {
		if e = session.LockActor(ctx, tx, a); e != nil {
			return nil, e
		}
		tree, err := p.sharingTreePage(ctx, tx, a, q)
		if err != nil {
			return nil, err
		}
		if e = dbx.AuditRead(ctx, tx, a.ID, q.Base, uuid.Nil, q.Registration, "personnel_sharing_tree"); e != nil {
			return nil, e
		}
		return tree, tx.Commit()
	}
	if a.System || a.CrossBase {
		return nil, authenticator.ErrForbidden
	}
	if e = session.LockActor(ctx, tx, a); e != nil {
		return nil, e
	}
	var g HRGrant
	if q.View == "self" {
		q = HRQuery{View: "self", Person: a.ID}
		if e = tx.QueryRowContext(ctx, "SELECT home_base_id FROM account WHERE id=?", a.ID[:]).Scan(&q.Base); e != nil {
			return nil, e
		}
		g = HRGrant{Base: q.Base, Scope: HRScope{Fields: []string{"employment", "type", "staff", "position"}}}
	} else if q.Duty != uuid.Nil {
		duty, err := organization.ActiveDuty(ctx, tx, a.ID, q.Org)
		path, err2 := organization.Hierarchy(ctx, tx, q.Org)
		if err != nil || err2 != nil || duty != q.Duty || path[0].ID != q.Base {
			return nil, authenticator.ErrForbidden
		}
		g = HRGrant{Base: q.Base, Scope: HRScope{Org: q.Org, Fields: []string{"position"}}, Role: "duty"}
	} else {
		g, e = hrGrant(ctx, tx, q.Grant, a.ID, q.Base)
		if e != nil {
			return nil, e
		}
	}
	audit.ScopeOrg, audit.Subject = q.Base, q.Person
	audit.SafeDetails["fields"] = g.Scope.Fields
	audit.SafeDetails["grant_version"] = g.Version
	audit.SafeDetails["grant_scope"] = g.Scope
	if g.Role == "duty" {
		audit.ActingOrg = q.Org
	}
	history := slices.Contains(g.Scope.Fields, "history")
	if !history && (q.Revision > 0 || q.At != nil || q.View == "history") {
		return nil, authenticator.ErrForbidden
	}
	var out any
	switch q.View {
	case "registrations", "sharing_orgs", "sharing_detail", "sharing_tree":
		if q.Person != uuid.Nil {
			return nil, engine.ErrInput
		}
		if !canConfirmHR(g) {
			return nil, authenticator.ErrForbidden
		}
		out, e = p.sharingHR(ctx, tx, a, q)
	case "audit":
		if g.Scope.Org != uuid.Nil || !slices.Contains(g.Scope.Fields, "audit") {
			return nil, authenticator.ErrForbidden
		}
		out, e = p.auditHR(ctx, tx, a, q)
	case "grant_history", "grants":
		if g.Role != "lead" && !(g.Role == "duty" && q.Org == q.Base) {
			return nil, authenticator.ErrForbidden
		}
		if q.View == "grant_history" {
			out, e = p.grantHistoryHR(ctx, tx, a, q, g)
		} else {
			out, e = hrGrants(ctx, tx, " AND g.base_id=?", q.Base[:])
		}
	case "positions":
		if !slices.Contains(g.Scope.Fields, "position") {
			return nil, authenticator.ErrForbidden
		}
		var entries []PositionEntry
		rows, err := tx.QueryContext(ctx, "SELECT id,code,name,enabled,version FROM position_entry WHERE base_id=? AND enabled ORDER BY code", q.Base[:])
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var v PositionEntry
			if err = rows.Scan(&v.ID, &v.Code, &v.Name, &v.Enabled, &v.Version); err != nil {
				return nil, err
			}
			entries = append(entries, v)
		}
		out, e = entries, rows.Err()
	case "requests", "tasks":
		out, e = p.requestsHR(ctx, tx, a, q, g)
	case "self", "people", "history", "export":
		if q.View == "export" && !slices.Contains(g.Scope.Fields, "export") {
			return nil, authenticator.ErrForbidden
		}
		out, e = p.peopleHR(ctx, tx, a, q, g)
	case "candidates":
		if g.Scope.Org != uuid.Nil || q.Person == uuid.Nil || hrTarget(ctx, tx, q.Base, q.Person, false) != nil || q.Person == a.ID {
			return nil, authenticator.ErrForbidden
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,source_kind,evidence,state FROM personnel_candidate WHERE person_id=? AND state IN ('pending','conflict') ORDER BY id`, q.Person[:])
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []any{}
		for rows.Next() {
			var id uuid.UUID
			var kind, state string
			var raw []byte
			if err = rows.Scan(&id, &kind, &raw, &state); err != nil {
				return nil, err
			}
			if slices.Contains(g.Scope.Fields, kind) {
				items = append(items, map[string]any{"id": id, "kind": kind, "state": state, "evidence": jsontext.Value(raw)})
			}
		}
		out, e = items, rows.Err()
	case "draft_files":
		out, e = p.otherDraftFiles(ctx, tx, a, q, g)
	case "files", "download":
		out, e = filesHR(ctx, tx, a, &q, g)
	default:
		return nil, engine.ErrInput
	}
	if e != nil {
		return nil, e
	}
	if q.View == "download" {
		files := out.([]HRFile)
		if len(files) != 1 || files[0].ID != q.File {
			return nil, authenticator.ErrMissing
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		body, err := p.Blobs.Document(ctx, p.db, q.File)
		if err != nil {
			return nil, err
		}
		file := files[0]
		if len(body) != file.Size || digest(body) != file.Digest {
			return nil, authenticator.ErrReconcile
		}
		tx, e = dbx.Begin(ctx, p.db)
		if e != nil {
			return nil, e
		}
		defer tx.Rollback()
		out = hrFileDownload{file: file, body: body}
	}
	meta := audit.SafeDetails
	meta["revision"] = q.Revision
	switch v := out.(type) {
	case Page[HRGrantRecord]:
		meta["count"] = len(v.Data)
	case Page[AuditEntry]:
		meta["count"] = len(v.Data)
	case Page[HRChoice]:
		meta["count"] = len(v.Data)
	case Page[HRPerson]:
		meta["count"] = len(v.Data)
	case Page[HRRequest]:
		meta["count"] = len(v.Data)
	case Page[draftFile]:
		meta["count"] = len(v.Data)
	case []HRFile:
		meta["count"] = len(v)
	case hrFileDownload:
		meta["count"] = 1
	}
	if e = dbx.AuditReadDetails(ctx, tx, a.ID, q.Base, q.Person, uuid.Nil, "personnel_"+q.View, meta); e != nil {
		return nil, e
	}
	return out, tx.Commit()
}
func (p *Service) requestsHR(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery, g HRGrant) (Page[HRRequest], error) {
	out := Page[HRRequest]{Data: []HRRequest{}}
	scope, anchor, e := p.lookupCursor(a, q)
	if e != nil {
		return out, e
	}
	// Only the displayed masks and already visible identifiers are searchable.
	rows, e := tx.QueryContext(ctx, `SELECT r.id,IF(CHAR_LENGTH(p.display_name)>1,LEFT(p.display_name,1),NULL),
 IF(CHAR_LENGTH(u.display_name)>1,LEFT(u.display_name,1),NULL),
 IF(CHAR_LENGTH(v.display_name)>1,LEFT(v.display_name,1),NULL)
 FROM personnel_request r
 LEFT JOIN account p ON p.id=r.person_id AND p.home_base_id=r.base_id
 LEFT JOIN account u ON u.id=r.applicant AND u.home_base_id=r.base_id
 LEFT JOIN account v ON v.id=r.reviewer AND v.home_base_id=r.base_id
 WHERE r.base_id=? AND r.id>? AND (? IS NULL OR r.id=?) AND (? IS NULL OR r.person_id=?) AND (?='' OR r.state=?)
 AND ((?='tasks' AND r.state='pending' AND r.expires_at>UTC_TIMESTAMP(6)) OR (?='requests' AND r.applicant=?)) ORDER BY r.id`,
		q.Base[:], anchor.After[:], dbx.NullableID(q.Request), q.Request[:], dbx.NullableID(q.Person), q.Person[:], q.State, q.State, q.View, q.View, a.ID[:])
	if e != nil {
		return out, e
	}
	type summary struct {
		id                          uuid.UUID
		person, applicant, reviewer sql.NullString
	}
	var items []summary
	for rows.Next() {
		var item summary
		if e = rows.Scan(&item.id, &item.person, &item.applicant, &item.reviewer); e != nil {
			rows.Close()
			return out, e
		}
		items = append(items, item)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return out, e
	}
	mask := func(name sql.NullString) string {
		if name.String == "" {
			return ""
		}
		return name.String + "**"
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	for _, item := range items {
		id := item.id
		r, e := readHRRequest(ctx, tx, id)
		if e != nil {
			return out, e
		}
		if q.View == "tasks" {
			if r.Applicant == a.ID || r.In.authorized(ctx, tx, r.Applicant, r.In.Grant, false) != nil || r.In.authorized(ctx, tx, a.ID, g.ID, true) != nil {
				continue
			}
		} else if r.In.Grant != g.ID || r.In.Duty != q.Duty || r.In.authorized(ctx, tx, a.ID, g.ID, false) != nil {
			continue
		}
		r.PersonLabel, r.ApplicantLabel, r.ReviewerLabel = mask(item.person), mask(item.applicant), mask(item.reviewer)
		if search != "" {
			values := []string{r.PersonLabel, r.ApplicantLabel, r.ReviewerLabel, id.String(), r.In.Person.String(), r.Applicant.String()}
			if r.Reviewer != uuid.Nil {
				values = append(values, r.Reviewer.String())
			}
			if !slices.ContainsFunc(values, func(v string) bool { return strings.Contains(strings.ToLower(v), search) }) {
				continue
			}
		}
		if len(out.Data) == pageSize {
			out.Next, e = p.sealPageCursor(scope, anchor)
			return out, e
		}
		if q.View == "tasks" && q.Request != uuid.Nil {
			view, e := previewHR(ctx, tx, r.In, false)
			// A pending request may no longer be approvable. Keep its scoped
			// comparison available for rejection, without issuing a fresh token.
			switch e {
			case nil:
			case authenticator.ErrConflict, authenticator.ErrVersion:
				if view.Conflict == "" {
					view.Conflict = "changed"
				}
				view.Token = ""
				view.After = r.In.Changes
			default:
				return out, e
			}
			view.scopeWarnings(ctx, tx, g)
			r.Impact = &view
		}
		r.Decision.Reason = ""
		r.Decision.Files = nil
		out.Data = append(out.Data, r)
		anchor.After = id
	}
	return out, nil
}
func (p *Service) peopleHR(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery, g HRGrant) (Page[HRPerson], error) {
	out := Page[HRPerson]{Data: []HRPerson{}}
	if (q.From != "" || q.To != "") && !slices.Contains(g.Scope.Fields, "employment") {
		return out, authenticator.ErrForbidden
	}
	if q.From != "" && personnel.Day(q.From).IsZero() || q.To != "" && (personnel.Day(q.To).IsZero() || q.To < q.From) || q.Revision > 0 && q.Person == uuid.Nil {
		return out, engine.ErrInput
	}
	now, e := dbTime(ctx, tx)
	if e != nil {
		return out, e
	}
	if q.At != nil {
		now = q.At.UTC()
	}
	scope, anchor, e := p.lookupCursor(a, q)
	if e != nil {
		return out, e
	}
	ids, e := hrIDs(ctx, tx, `SELECT id FROM account a WHERE home_base_id=? AND kind='standard' AND id>? AND (? IS NULL OR id=?)
 AND NOT EXISTS(SELECT 1 FROM system_admin sa WHERE sa.account_id=a.id)
 AND (LOCATE(?,display_name)>0 OR BIN_TO_UUID(id)=?) ORDER BY id`, q.Base[:], anchor.After[:], dbx.NullableID(q.Person), q.Person[:], strings.TrimSpace(q.Search), q.Search)
	if e != nil {
		return out, e
	}
	for _, id := range ids {
		if id == a.ID && q.View != "self" {
			continue
		}
		var v HRPerson
		v.ID = id
		v.Facts = personnel.Timeline{}
		var data []byte
		if e = tx.QueryRowContext(ctx, `SELECT a.display_name,COALESCE(r.version,0),r.facts FROM account a LEFT JOIN personnel_root r ON r.person_id=a.id WHERE a.id=?`, id[:]).Scan(&v.Name, &v.Version, &data); e != nil {
			return out, e
		}
		if q.Revision > 0 {
			if e = tx.QueryRowContext(ctx, "SELECT version,facts FROM personnel_revision WHERE person_id=? AND version=?", id[:], q.Revision).Scan(&v.Version, &data); e != nil {
				return out, operation.DomainError(e)
			}
		}
		if q.Person != uuid.Nil && v.Version > 0 && g.Scope.Org == uuid.Nil && includes(g.Scope.Fields, []string{"history", "files"}) {
			var source uuid.UUID
			if e = tx.QueryRowContext(ctx, "SELECT request_id FROM personnel_revision WHERE person_id=? AND version=?", id[:], v.Version).Scan(&source); e != nil {
				return out, e
			}
			if source != uuid.Nil {
				r, err := readHRRequest(ctx, tx, source)
				if err != nil {
					return out, err
				}
				canReadDecision := a.ID == r.Reviewer || slices.Contains(g.Scope.Fields, "audit")
				if r.In.Person == id && r.In.Base == q.Base && includes(g.Scope.Fields, r.In.required()) && (len(r.In.Files) > 0 || len(r.Decision.Files) > 0 && canReadDecision) {
					v.Source = source
				}
			}
		}
		var t personnel.Timeline
		if len(data) > 0 {
			if e = json.Unmarshal(data, &t); e != nil {
				return out, e
			}
		}
		var rels []uuid.UUID
		if g.Scope.Org != uuid.Nil {
			rows, e := tx.QueryContext(ctx, "SELECT id,org_id FROM membership WHERE account_id=? AND started_at<=? AND (ended_at IS NULL OR ended_at>?)", id[:], now, now)
			if e != nil {
				return out, e
			}
			type rel struct{ id, org uuid.UUID }
			var all []rel
			for rows.Next() {
				var r rel
				if e = rows.Scan(&r.id, &r.org); e != nil {
					rows.Close()
					return out, e
				}
				all = append(all, r)
			}
			if e = rows.Err(); e != nil {
				return out, e
			}
			rows.Close()
			for _, r := range all {
				if g.covers(ctx, tx, r.org) {
					rels = append(rels, r.id)
				}
			}
			if len(rels) == 0 {
				continue
			}
		}
		if q.Person != uuid.Nil && q.View != "self" && slices.Contains(g.Scope.Fields, "position") {
			rows, e := tx.QueryContext(ctx, "SELECT m.id,m.org_id,o.name,m.started_at FROM membership m JOIN organization o ON o.id=m.org_id WHERE m.account_id=? AND m.live_slot=1", id[:])
			if e != nil {
				return out, e
			}
			for rows.Next() {
				var rel HRRelation
				if e = rows.Scan(&rel.ID, &rel.Org, &rel.Name, &rel.Start); e != nil {
					rows.Close()
					return out, e
				}
				if g.Scope.Org == uuid.Nil || slices.Contains(rels, rel.ID) {
					v.Relations = append(v.Relations, rel)
				}
			}
			if e = rows.Err(); e != nil {
				return out, e
			}
			rows.Close()
		}
		v.State = "verified"
		if v.Version == 0 {
			v.State = "missing"
		}
		var unverified []string
		if q.View != "self" && q.Revision == 0 && g.Scope.Org == uuid.Nil {
			rows, err := tx.QueryContext(ctx, "SELECT DISTINCT source_kind FROM personnel_candidate WHERE person_id=? AND state IN ('pending','conflict')", id[:])
			if err != nil {
				return out, err
			}
			for rows.Next() {
				var kind string
				if err = rows.Scan(&kind); err != nil {
					rows.Close()
					return out, err
				}
				if slices.Contains(g.Scope.Fields, kind) {
					v.State = "unverified"
					unverified = append(unverified, map[string]string{"employment": "employment_start", "staff": "staff_number", "position": "position"}[kind])
				}
			}
			rows.Close()
			if err = rows.Err(); err != nil {
				return out, err
			}
		}
		if q.State != "" && q.State != v.State {
			continue
		}
		for _, f := range t {
			if !slices.Contains(g.Scope.Fields, f.Kind) || g.Scope.Org != uuid.Nil && !slices.Contains(rels, f.Membership) {
				continue
			}
			if g.Scope.Org == uuid.Nil && f.Kind == "position" {
				rels = append(rels, f.Membership)
			}
			if q.View == "history" || q.Revision != 0 || !f.Void && f.Span().Covers(now) {
				v.Facts = append(v.Facts, f)
			}
		}
		var fields []string
		for _, kind := range g.Scope.Fields {
			fields = append(fields, map[string][]string{"employment": {"employment_start", "employment_until", "employment_status"}, "staff": {"staff_number"}, "type": {"personnel_type"}, "position": {"position"}, "contract": {"contract_period", "probation_period"}}[kind]...)
		}
		v.Fields = t.Project(now, fields, rels, unverified)
		if q.View == "self" {
			v.Facts = nil
		}
		date, _ := v.Fields["employment_start"].Value.(string)
		if q.From != "" && date < q.From || q.To != "" && (date == "" || date > q.To) {
			continue
		}
		if len(out.Data) == pageSize {
			out.Next, e = p.sealPageCursor(scope, anchor)
			return out, e
		}
		out.Data = append(out.Data, v)
		anchor.After = id
	}
	return out, nil
}
func filesHR(ctx context.Context, tx *sql.Tx, a session.Actor, q *HRQuery, g HRGrant) ([]HRFile, error) {
	if !slices.Contains(g.Scope.Fields, "files") || q.Request == uuid.Nil {
		return nil, authenticator.ErrForbidden
	}
	r, e := readHRRequest(ctx, tx, q.Request)
	if e != nil {
		return nil, e
	}
	if r.In.Base != q.Base || r.In.Person == a.ID || !includes(g.Scope.Fields, r.In.required()) || g.Scope.Org != uuid.Nil {
		return nil, authenticator.ErrForbidden
	}
	if r.State == "pending" {
		now, err := dbTime(ctx, tx)
		if err != nil {
			return nil, err
		}
		if !now.Before(r.Expires) || r.In.authorized(ctx, tx, r.Applicant, r.In.Grant, false) != nil || a.ID == r.Applicant && q.Grant != r.In.Grant || a.ID != r.Applicant && r.In.authorized(ctx, tx, a.ID, q.Grant, true) != nil {
			return nil, authenticator.ErrForbidden
		}
	} else if !slices.Contains(g.Scope.Fields, "history") || r.State != "effective" && a.ID != r.Applicant && a.ID != r.Reviewer {
		return nil, authenticator.ErrForbidden
	}
	var revision uint64
	e = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT v.version FROM personnel_request r JOIN personnel_revision v
 ON v.person_id=r.person_id AND v.version=r.result_version AND v.request_id=r.id WHERE r.id=? AND r.person_id=?),0)`, q.Request[:], r.In.Person[:]).Scan(&revision)
	if e != nil {
		return nil, e
	}
	person, requestedRevision := q.Person, q.Revision
	q.Person, q.Revision = r.In.Person, revision
	audit := dbx.RequestAudit(ctx)
	audit.Subject = q.Person
	if audit.SafeDetails != nil {
		audit.SafeDetails["revision"] = revision
	}
	if (person != uuid.Nil && person != q.Person) || (requestedRevision != 0 && requestedRevision != q.Revision) {
		return nil, authenticator.ErrConflict
	}
	rows, e := tx.QueryContext(ctx, "SELECT id,category,name,size_bytes,digest,content_type,COALESCE(revision,0),object_id FROM personnel_file WHERE request_id=? AND person_id=? AND bound AND (? IS NULL OR id=?)", q.Request[:], q.Person[:], dbx.NullableID(q.File), q.File[:])
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	files := []HRFile{}
	for rows.Next() {
		var f HRFile
		if e = rows.Scan(&f.ID, &f.Category, &f.Name, &f.Size, &f.Digest, &f.Media, &f.Revision, &f.Object); e != nil {
			return nil, e
		}
		if f.Category != "decision" || a.ID == r.Reviewer || slices.Contains(g.Scope.Fields, "audit") {
			if f.Revision != revision {
				return nil, authenticator.ErrReconcile
			}
			files = append(files, f)
		}
	}
	return files, rows.Err()
}

type hrFileDownload struct {
	file HRFile
	body []byte
}

func (p *Service) DownloadHR(ctx context.Context, a session.Actor, q HRQuery) (HRFile, []byte, error) {
	q.View = "download"
	v, e := p.queryHR(ctx, a, q)
	if e != nil {
		return HRFile{}, nil, e
	}
	download := v.(hrFileDownload)
	return download.file, download.body, nil
}

type ConfirmHR struct {
	HRContext
	Registration uuid.UUID         `json:"registration_id"`
	Policy       memberfeed.Policy `json:"policy"`
	Version      uint64            `json:"expected_version,string"`
	ScopeVersion string            `json:"scope_version,omitempty"`
	TreeVersion  string            `json:"tree_version,omitempty"`
}

func (p *Service) ConfirmHR(ctx context.Context, a session.Actor, key string, in ConfirmHR) (operation.Result, error) {
	audit := beginHRWriteAudit(ctx, a, "personnel_confirm")
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_confirm", key, in, func(ctx context.Context, tx *sql.Tx) error {
		if e := lockHR(ctx, tx, a, in.Base, uuid.Nil); e != nil {
			return e
		}
		if e := scopeHRSharingAudit(ctx, tx, audit, in.Base, in.Registration, in.Version, in.Policy); e != nil {
			return e
		}
		g, e := auditedHRGrant(ctx, tx, a.ID, in.Base, in.Grant, audit)
		if e != nil || !canConfirmHR(g) {
			return authenticator.ErrForbidden
		}
		return nil
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		_, coverage, e := application.ValidateHRSharing(ctx, tx, in.Base, in.Registration, in.Version, &in.Policy)
		if e != nil {
			return operation.Result{}, e
		}
		if in.TreeVersion != "" {
			tree, e := application.ReadSharingTree(ctx, tx, in.Base, in.Registration)
			if e != nil {
				return operation.Result{}, e
			}
			if tree.Revision != in.TreeVersion {
				return operation.Result{}, authenticator.ErrVersion
			}
		}
		if in.ScopeVersion != "" && in.ScopeVersion != coverage.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		if in.ScopeVersion == "" && in.TreeVersion == "" && (len(in.Policy.OrgRoots)+len(in.Policy.HistoryRoots) != 0) {
			return operation.Result{}, engine.ErrInput
		}
		raw, e := json.Marshal(in.Policy)
		if e != nil {
			return operation.Result{}, e
		}
		id := uuid.New()
		_, e = tx.ExecContext(ctx, "INSERT INTO personnel_confirmation(id,registration_id,grant_id,policy) VALUES(?,?,?,JSON_OBJECT('version',?,'grant',CAST(? AS JSON),'scope_version',?))", id[:], in.Registration[:], in.Grant[:], in.Version, raw, coverage.Version)
		if e != nil {
			return operation.Result{}, e
		}
		details := map[string]any{"grant_id": in.Grant, "registration_version": in.Version, "confirmation_id": id,
			"policy_digest": memberfeed.Hash(in.Policy), "read": in.Policy.Read, "subscribe": in.Policy.Subscribe}
		if e = operation.AuditDetails(ctx, tx, a.ID, in.Base, uuid.Nil, in.Registration, op, "personnel_confirm", details); e != nil {
			return operation.Result{}, e
		}
		log := memberactivity.Log{Operation: op, Actor: a.ID, Org: in.Base}
		return operation.Result{ID: id, State: "confirmed"}, application.NotifyPersonnelSharing(ctx, tx, log, in.Registration, id, "confirmed")
	})
}
