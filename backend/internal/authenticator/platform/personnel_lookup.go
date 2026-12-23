package platform

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

func canConfirmHR(g HRGrant) bool {
	return g.Role == "lead" && g.Scope.Org == uuid.Nil && slices.Contains(g.Scope.Fields, "confirm")
}

type HRSharingDraft struct {
	Base         uuid.UUID         `json:"base_id"`
	Registration uuid.UUID         `json:"registration_id"`
	Version      uint64            `json:"expected_version,string"`
	Policy       memberfeed.Policy `json:"policy"`
	TreeVersion  string            `json:"tree_version,omitempty"`
}

type sharingEnvelope struct {
	HRSharingDraft
	Until        time.Time
	ScopeVersion string `json:"scope_version,omitempty"`
}

const draftScope = "personnel-sharing-draft/"

func (p *Service) PrepareHRSharing(ctx context.Context, a session.Actor, in HRSharingDraft) (map[string]string, error) {
	audit := beginHRWriteAudit(ctx, a, "personnel_prepare_sharing")
	tx, e := dbx.Begin(ctx, p.db)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = session.LockActor(ctx, tx, a); e != nil {
		return nil, e
	}
	if e = scopeHRSharingAudit(ctx, tx, audit, in.Base, in.Registration, in.Version, in.Policy); e != nil {
		return nil, e
	}
	if !a.System {
		return nil, authenticator.ErrForbidden
	}
	_, coverage, e := application.ValidateHRSharing(ctx, tx, in.Base, in.Registration, in.Version, &in.Policy)
	if e != nil {
		return nil, e
	}
	if in.TreeVersion != "" {
		tree, err := application.ReadSharingTree(ctx, tx, in.Base, in.Registration)
		if err != nil {
			return nil, err
		}
		if tree.Revision != in.TreeVersion {
			return nil, authenticator.ErrVersion
		}
	}
	raw, e := json.Marshal(sharingEnvelope{HRSharingDraft: in, ScopeVersion: coverage.Version})
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM personnel_sharing_draft WHERE expires_at<=UTC_TIMESTAMP(6) ORDER BY expires_at LIMIT 128`); e != nil {
		return nil, e
	}
	id := uuid.New()
	if _, e = tx.ExecContext(ctx, `INSERT INTO personnel_sharing_draft(id,registration_id,body,expires_at)
 VALUES(?,?,?,TIMESTAMPADD(DAY,1,UTC_TIMESTAMP(6)))`, id[:], in.Registration[:], raw); e != nil {
		return nil, e
	}
	if e = dbx.AuditRead(ctx, tx, a.ID, in.Base, uuid.Nil, in.Registration, "personnel_prepare_sharing"); e != nil {
		return nil, e
	}
	return map[string]string{"draft": id.String()}, tx.Commit()
}

func (p *Service) lookupCursor(a session.Actor, q HRQuery) (string, pageCursor, error) {
	cursor := q.Cursor
	q.Cursor = ""
	scope := "hr/" + a.ID.String() + memberfeed.Hash(q)
	anchor, e := p.parsePageCursor(scope, cursor)
	return scope, anchor, e
}

type HRChoice struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Version uint64    `json:"version,string,omitzero"`
}

type sharingTreePage struct {
	application.SharingTree
	Next string `json:"next_cursor,omitempty"`
}

// Policy validation needs the complete hierarchy. Only the wire response is
// paginated, and a changed snapshot invalidates all outstanding cursors.
func (p *Service) sharingTreePage(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery) (sharingTreePage, error) {
	var page sharingTreePage
	scope, anchor, err := p.lookupCursor(a, q)
	if err != nil {
		return page, err
	}
	page.SharingTree, err = application.ReadSharingTree(ctx, tx, q.Base, q.Registration)
	if err != nil {
		return page, err
	}
	if q.Cursor != "" {
		if anchor.Side != page.Revision {
			return page, authenticator.ErrVersion
		}
		i := slices.IndexFunc(page.Nodes, func(n application.SharingOrganization) bool { return n.ID == anchor.After })
		if i < 0 {
			return page, engine.ErrInput
		}
		page.Nodes = page.Nodes[i+1:]
	}
	const limit = 5000
	if len(page.Nodes) > limit {
		page.Nodes = page.Nodes[:limit]
		anchor.After, anchor.Side = page.Nodes[limit-1].ID, page.Revision
		page.Next, err = p.sealPageCursor(scope, anchor)
	}
	return page, err
}

func (p *Service) sharingHR(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery) (any, error) {
	if q.View == "sharing_tree" {
		if q.Base == uuid.Nil {
			return nil, engine.ErrInput
		}
		return p.sharingTreePage(ctx, tx, a, q)
	}
	if q.View == "sharing_detail" {
		var d sharingEnvelope
		if id, err := uuid.Parse(q.Draft); err == nil {
			var raw []byte
			e := tx.QueryRowContext(ctx, `SELECT d.body FROM personnel_sharing_draft d JOIN app_registration r ON r.id=d.registration_id
 WHERE d.id=? AND r.base_id=? AND d.expires_at>UTC_TIMESTAMP(6)`, id[:], q.Base[:]).Scan(&raw)
			if e == sql.ErrNoRows {
				return nil, authenticator.ErrMissing
			}
			if e != nil {
				return nil, e
			}
			if e = json.Unmarshal(raw, &d); e != nil {
				return nil, e
			}
		} else {
			sealed, e := base64.RawURLEncoding.DecodeString(q.Draft)
			if e != nil {
				return nil, engine.ErrInput
			}
			raw, e := p.cipher.Open(draftScope+q.Base.String(), sealed)
			if e != nil || json.Unmarshal([]byte(raw), &d) != nil || !d.Until.After(time.Now()) {
				return nil, engine.ErrInput
			}
		}
		if d.Base != q.Base {
			return nil, engine.ErrInput
		}
		name, coverage, e := application.ValidateHRSharing(ctx, tx, d.Base, d.Registration, d.Version, &d.Policy)
		if e != nil {
			return nil, e
		}
		if d.ScopeVersion != "" && d.ScopeVersion != coverage.Version {
			return nil, authenticator.ErrVersion
		}
		return struct {
			HRSharingDraft
			Name string `json:"name"`
			application.SharingCoverage
		}{d.HRSharingDraft, name, coverage}, nil
	}
	scope, c, e := p.lookupCursor(a, q)
	if e != nil {
		return nil, e
	}
	query := `SELECT r.id,r.name,r.version FROM app_registration r JOIN app_directory d ON d.registration_id=r.id
 WHERE r.base_id=? AND r.session_policy='managed' AND r.state<>'closed' AND (r.close_at IS NULL OR r.close_at>UTC_TIMESTAMP(6))
 AND d.mapping_mode='complete' AND d.permission='mirror'`
	if q.View == "sharing_orgs" {
		// Same four levels and exact base as organization.Hierarchy. Inactive
		// organizations can still be referenced by historical sharing policies.
		query = `WITH RECURSIVE tree AS (SELECT id,name,1 AS depth FROM organization WHERE id=? AND kind='base'
 UNION ALL SELECT o.id,o.name,t.depth+1 FROM organization o JOIN tree t ON o.parent_id=t.id WHERE t.depth<4)
 SELECT r.id,r.name,0 FROM tree r WHERE TRUE`
	}
	rows, e := tx.QueryContext(ctx, query+` AND r.id>? AND (LOCATE(?,r.name)>0 OR BIN_TO_UUID(r.id)=?) ORDER BY r.id LIMIT ?`, q.Base[:], c.After[:], strings.TrimSpace(q.Search), q.Search, pageSize+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	page := Page[HRChoice]{Data: []HRChoice{}}
	for rows.Next() {
		if len(page.Data) == pageSize {
			page.Next, e = p.sealPageCursor(scope, c)
			return page, e
		}
		var item HRChoice
		if e = rows.Scan(&item.ID, &item.Name, &item.Version); e != nil {
			return nil, e
		}
		page.Data = append(page.Data, item)
		c.After = item.ID
	}
	return page, rows.Err()
}

type HRGrantRecord struct {
	HRGrant
	State        string              `json:"state"`
	Issuer       uuid.UUID           `json:"issuer"`
	IssuedReason string              `json:"issued_reason,omitempty"`
	Transitions  []HRGrantTransition `json:"transitions,omitempty"`
}

type HRGrantTransition struct {
	Version   uint64    `json:"version,string"`
	Operation uuid.UUID `json:"operation_id"`
	Reason    string    `json:"reason"`
}

func (p *Service) grantHistoryHR(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery, g HRGrant) (Page[HRGrantRecord], error) {
	page := Page[HRGrantRecord]{Data: []HRGrantRecord{}}
	scope, c, e := p.lookupCursor(a, q)
	if e != nil {
		return page, e
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,account_id,issuer,authority,role,scope,valid_from,valid_until,version,reason,
 IF(state='active','expired',state) FROM personnel_grant WHERE base_id=? AND id>?
 AND (state<>'active' OR valid_until<=UTC_TIMESTAMP(6)) AND (? OR authority=?)
 AND (? IS NULL OR account_id=?) ORDER BY id LIMIT ?`, q.Base[:], c.After[:], g.Role == "duty", g.ID[:], dbx.NullableID(q.Person), q.Person[:], pageSize+1)
	if e != nil {
		return page, e
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Data) == pageSize {
			page.Next, e = p.sealPageCursor(scope, c)
			if e != nil {
				return page, e
			}
			break
		}
		var r HRGrantRecord
		r.Base = q.Base
		var raw []byte
		if e = rows.Scan(&r.ID, &r.Account, &r.Issuer, &r.Authority, &r.Role, &raw, &r.From, &r.Until, &r.Version, &r.IssuedReason, &r.State); e != nil {
			return page, e
		}
		if e = json.Unmarshal(raw, &r.Scope); e != nil {
			return page, e
		}
		page.Data = append(page.Data, r)
		c.After = r.ID
	}
	if e = rows.Err(); e != nil {
		return page, e
	}
	rows.Close()
	if len(page.Data) == 0 {
		return page, nil
	}
	byID := make(map[uuid.UUID]*HRGrantRecord, len(page.Data))
	args := make([]any, 0, len(page.Data))
	for i := range page.Data {
		r := &page.Data[i]
		byID[r.ID] = r
		args = append(args, r.ID[:])
	}
	transitions, e := tx.QueryContext(ctx, `SELECT grant_id,version,operation_id,reason FROM personnel_grant_transition
		WHERE version>1 AND grant_id IN (`+strings.Repeat("?,", len(args)-1)+`?) ORDER BY grant_id,version`, args...)
	if e != nil {
		return page, e
	}
	defer transitions.Close()
	for transitions.Next() {
		var id uuid.UUID
		var transition HRGrantTransition
		if e = transitions.Scan(&id, &transition.Version, &transition.Operation, &transition.Reason); e != nil {
			return page, e
		}
		byID[id].Transitions = append(byID[id].Transitions, transition)
	}
	return page, transitions.Err()
}

func (p *Service) auditHR(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery) (Page[AuditEntry], error) {
	page := Page[AuditEntry]{Data: []AuditEntry{}}
	scope, c, e := p.lookupCursor(a, q)
	if e != nil {
		return page, e
	}
	query := `SELECT id,occurred_at,actor_id,subject_id,registration_id,action,outcome,result_code,operation_id,request_id,scope_org_id,acting_org_id,safe_details
 FROM audit_entry WHERE scope_org_id=? AND (LEFT(action,10)='personnel_' OR LEFT(action,17)='stream_personnel_')
 AND retain_until>UTC_TIMESTAMP(6)
 AND (? IS NULL OR subject_id=?) AND (?='' OR action=?)`
	args := []any{q.Base[:], dbx.NullableID(q.Person), q.Person[:], q.Search, q.Search}
	if c.After != uuid.Nil {
		query += " AND (occurred_at<? OR (occurred_at=? AND id<?))"
		args = append(args, c.At, c.At, c.After[:])
	}
	rows, e := tx.QueryContext(ctx, query+" ORDER BY occurred_at DESC,id DESC LIMIT ?", append(args, pageSize+1)...)
	if e != nil {
		return page, e
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Data) == pageSize {
			page.Next, e = p.sealPageCursor(scope, c)
			return page, e
		}
		var v AuditEntry
		var details []byte
		if e = rows.Scan(&v.ID, &v.At, &v.Actor, &v.Subject, &v.Registration, &v.Action, &v.Outcome, &v.Result,
			&v.Operation, &v.Request, &v.Org, &v.ActingOrg, &details); e != nil {
			return page, e
		}
		if len(details) > 0 {
			if e = json.Unmarshal(details, &v.Details); e != nil {
				return page, e
			}
			delete(v.Details, "reason")
		}
		page.Data = append(page.Data, v)
		c.After, c.At = v.ID, v.At
	}
	return page, rows.Err()
}
