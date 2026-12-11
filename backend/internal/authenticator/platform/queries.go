package platform

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type Person struct {
	ID      uuid.UUID `json:"id"`
	Login   string    `json:"login_name"`
	Display string    `json:"display_name"`
	State   string    `json:"state"`
	Frozen  bool      `json:"frozen"`
	Version uint64    `json:"version,string"`
}
type Relation struct {
	ID   uuid.UUID `json:"id"`
	Org  uuid.UUID `json:"organization_id"`
	Name string    `json:"name"`
	Path string    `json:"ancestor_path"`
	Kind string    `json:"kind,omitempty"`
}
type Me struct {
	Person
	NavigationScope  string     `json:"navigation_scope"`
	Email            string     `json:"email"`
	Phone            string     `json:"phone"`
	Alias            string     `json:"login_alias"`
	TimeZone         string     `json:"time_zone"`
	Kind             string     `json:"kind"`
	System           bool       `json:"system_admin"`
	Base             uuid.UUID  `json:"base_id"`
	Duties           []Relation `json:"duties"`
	Memberships      []Relation `json:"memberships"`
	SessionExpiresAt time.Time  `json:"session_expires_at"`
	AuthenticatedAt  time.Time  `json:"session_authenticated_at"`
}

func (p *Service) Me(ctx context.Context, a session.Actor) (Me, error) {
	scope := sha256.Sum256(append([]byte("console-navigation/"), a.Session[:]...))
	m := Me{System: a.System, NavigationScope: base64.RawURLEncoding.EncodeToString(scope[:])}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return m, err
	}
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.login_name,a.display_name,a.state,a.frozen,a.version,a.home_base_id,
		COALESCE(a.phone,''),COALESCE(e.display_email,''),COALESCE(i.name,''),a.kind,a.time_zone,
		LEAST(ms.expires_at,s.expires_at),ms.authenticated_at FROM account a
		JOIN management_session ms ON ms.id=? AND ms.account_id=a.id JOIN sso_session s ON s.sid=ms.sid
		LEFT JOIN email_claim e ON e.bound_account_id=a.id LEFT JOIN login_identifier i ON i.account_id=a.id AND i.active_slot=2 WHERE a.id=?`, a.Session[:], a.ID[:]).
		Scan(&m.ID, &m.Login, &m.Display, &m.State, &m.Frozen, &m.Version, &m.Base, &m.Phone, &m.Email, &m.Alias, &m.Kind, &m.TimeZone,
			&m.SessionExpiresAt, &m.AuthenticatedAt)
	if err != nil {
		return m, operation.DomainError(err)
	}
	if a.CrossBase {
		m.Duties, m.Memberships = []Relation{}, []Relation{}
		return m, tx.Commit()
	}
	m.Duties, err = relations(ctx, tx, "admin_duty", a.ID)
	if err != nil {
		return m, err
	}
	m.Memberships, err = relations(ctx, tx, "membership", a.ID)
	if err != nil {
		return m, err
	}
	return m, tx.Commit()
}

func relations(ctx context.Context, tx *sql.Tx, table string, id uuid.UUID) ([]Relation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.org_id,o.name,`+ancestorNames+`,o.kind FROM `+table+` r JOIN organization o ON o.id=r.org_id `+
		ancestorJoins+` WHERE r.account_id=? AND r.live_slot=1 AND o.state='active' ORDER BY o.name,r.id`, id[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Relation{}
	for rows.Next() {
		var r Relation
		if err := rows.Scan(&r.ID, &r.Org, &r.Name, &r.Path, &r.Kind); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Service) Organizations(ctx context.Context, a session.Actor, acting uuid.UUID) ([]organization.Organization, error) {
	if a.System {
		rows, err := p.db.QueryContext(ctx, "SELECT "+organization.Columns+" FROM organization ORDER BY name,id LIMIT 250")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		return organization.Scan(rows)
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return nil, err
	}
	if _, err := organization.ActiveDuty(ctx, tx, a.ID, acting); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+organization.Columns+" FROM organization WHERE state='active' AND (id=? OR parent_id=?) ORDER BY name,id", acting[:], acting[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, err := organization.Scan(rows)
	if err != nil {
		return nil, err
	}
	rows.Close()
	return out, tx.Commit()
}

type Member struct {
	Person
	AvatarPreview
	HireDate       *string   `json:"hire_date"`
	HireDateExempt bool      `json:"hire_date_exempt"`
	Membership     uuid.UUID `json:"membership_id"`
	Kind           string    `json:"kind,omitempty"`
	Alias          string    `json:"login_alias,omitempty"`
	Phone          string    `json:"phone,omitempty"`
	Email          string    `json:"email,omitempty"`
	InRoster       bool      `json:"in_roster"`
	Position       string    `json:"position_name,omitempty"`
}

type RequestView struct {
	AvatarPreview
	ID           uuid.UUID      `json:"id"`
	Target       uuid.UUID      `json:"target_org_id"`
	Kind         string         `json:"kind"`
	State        string         `json:"state"`
	TargetName   string         `json:"organization"`
	Applicant    string         `json:"applicant"`
	Reason       string         `json:"reason"`
	Version      uint64         `json:"version,string"`
	Side         string         `json:"side"`
	StepOrg      uuid.UUID      `json:"step_org_id"`
	CanWithdraw  bool           `json:"can_withdraw"`
	CanAccept    bool           `json:"can_accept"`
	CanDecide    bool           `json:"can_decide"`
	AcceptedAt   *time.Time     `json:"candidate_accepted_at,omitempty"`
	Decision     string         `json:"decision,omitempty"`
	Steps        []RequestStep  `json:"steps,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	ExpiresAt    time.Time      `json:"expires_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DecidedAt    *time.Time     `json:"decided_at,omitempty"`
	IsApplicant  bool           `json:"is_applicant"`
	Login        string         `json:"applicant_login_name,omitempty"`
	StepsScope   string         `json:"steps_scope,omitempty"`
	PendingSides []string       `json:"pending_sides,omitempty"`
	Impact       *RequestImpact `json:"impact,omitempty"`
}

type RequestStep struct {
	Side         string     `json:"side"`
	Organization string     `json:"organization"`
	Decision     string     `json:"decision,omitempty"`
	DecidedAt    *time.Time `json:"decided_at,omitempty"`
}

func (p *Service) Requests(ctx context.Context, a session.Actor, org uuid.UUID, view string, request uuid.UUID) ([]RequestView, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return nil, err
	}
	if view == "work" {
		if _, err := organization.RequireDuty(ctx, tx, a, org); err != nil {
			return nil, err
		}
	}
	out, err := requestRows(ctx, tx, a, org, view, request, nil, pageCursor{})
	if err != nil {
		return nil, err
	}
	if request != uuid.Nil && len(out) > 0 && (view == "personal" || view == "work") {
		if err := requestDetails(ctx, tx, a, org, view, out); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if view != "personal" || request != uuid.Nil {
		p.loadAvatars(ctx, len(out), func(i int) *AvatarPreview { return &out[i].AvatarPreview })
	}
	return out, nil
}

type RequestFilter struct {
	Personal                  bool
	Kind, State, Search, Side string
	Actionable                bool
	From, To                  time.Time
}

func (p *Service) RequestPage(ctx context.Context, a session.Actor, org uuid.UUID, cursor string, filter RequestFilter) (Page[RequestView], error) {
	var page Page[RequestView]
	filter.Search = strings.TrimSpace(filter.Search)
	if !enumFilter(filter.Kind, "register", "join", "transfer", "assign_child", "leave", "resign", "bootstrap") ||
		!enumFilter(filter.State, "pending", "approved", "rejected", "withdrawn", "expired", "invalid") ||
		!enumFilter(filter.Side, "source", "target", "superior", "system") || len([]rune(filter.Search)) > 160 ||
		(!filter.From.IsZero() && !filter.To.IsZero() && filter.From.After(filter.To)) {
		return page, engine.ErrInput
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	view := "work"
	if filter.Personal {
		if org != uuid.Nil || filter != (RequestFilter{Personal: true, State: filter.State}) {
			return page, engine.ErrInput
		}
		if err := session.LockActor(ctx, tx, a); err != nil {
			return page, err
		}
		view = "personal"
	} else if err := checkAuditScope(ctx, tx, a, org); err != nil {
		return page, err
	}
	params := url.Values{"view": {view}, "kind": {filter.Kind}, "state": {filter.State}, "actionable": {strconv.FormatBool(filter.Actionable)},
		"q": {filter.Search}, "side": {filter.Side}}
	if !filter.From.IsZero() {
		params.Set("from", filter.From.UTC().Format(time.RFC3339Nano))
	}
	if !filter.To.IsZero() {
		params.Set("to", filter.To.UTC().Format(time.RFC3339Nano))
	}
	scope := "request-page/" + a.ID.String() + "/" + org.String() + "?" + params.Encode()
	anchor, err := p.parsePageCursor(scope, cursor)
	if err != nil {
		return page, err
	}
	page.Data, err = requestRows(ctx, tx, a, org, view, uuid.Nil, &filter, anchor)
	if err != nil {
		return page, err
	}
	if len(page.Data) > pageSize {
		page.Data = page.Data[:pageSize]
		last := page.Data[pageSize-1]
		anchor.After, anchor.Side = last.ID, last.Side
		if filter.Personal {
			anchor.At = last.CreatedAt
		}
		page.Next, err = p.sealPageCursor(scope, anchor)
		if err != nil {
			return page, err
		}
	}
	if err := tx.Commit(); err != nil {
		return page, err
	}
	if !filter.Personal {
		p.loadAvatars(ctx, len(page.Data), func(i int) *AvatarPreview { return &page.Data[i].AvatarPreview })
	}
	return page, nil
}

const requestState = `IF(r.state='pending' AND r.expires_at<=UTC_TIMESTAMP(6),'expired',r.state)`
const actionableStep = `r.state='pending' AND r.expires_at>UTC_TIMESTAMP(6) AND s.decision IS NULL
	AND (r.kind<>'bootstrap' OR r.candidate_accepted_at IS NOT NULL)`
const personalRequestScope = `(r.initiator_id=? OR r.subject_id=?)`
const requestStepScope = `(r.kind IN ('bootstrap','assign_child') OR r.initiator_id IS NULL OR r.initiator_id<>?) AND (r.subject_id IS NULL OR r.subject_id<>?)
	AND (? OR (s.side<>'system' AND s.org_id=? AND EXISTS(SELECT 1 FROM admin_duty d WHERE d.org_id=s.org_id AND d.account_id=? AND d.live_slot=1)))`
const workRequestScope = `s.request_id IS NOT NULL AND (? OR s.org_id=?)`

func workRequestArgs(a session.Actor, org uuid.UUID) []any {
	return []any{a.ID[:], a.ID[:], a.System, org[:], a.ID[:], !a.System || org == uuid.Nil, org[:]}
}

func requestRows(ctx context.Context, tx *sql.Tx, a session.Actor, org uuid.UUID, view string, request uuid.UUID, filter *RequestFilter, anchor pageCursor) ([]RequestView, error) {
	join := "ON s.request_id=r.id AND " + requestStepScope
	where := "(? OR r.initiator_id=? OR r.subject_id=? OR s.request_id IS NOT NULL)"
	order := "r.created_at DESC,r.id,s.side"
	args := []any{a.ID[:], a.ID[:], view == "personal", a.ID[:], a.ID[:], a.System, a.ID[:], view == "personal"}
	switch view {
	case "personal":
		join = "ON FALSE"
		where = personalRequestScope
		args = append(args, a.ID[:], a.ID[:])
	case "work":
		where = workRequestScope
		args = append(args, workRequestArgs(a, org)...)
		order = "(r.state='pending' AND r.expires_at>UTC_TIMESTAMP(6) AND s.decision IS NULL) DESC," + order
	default:
		join += " AND s.decision IS NULL AND (r.kind<>'bootstrap' OR r.candidate_accepted_at IS NOT NULL)"
		args = append(args, a.ID[:], a.ID[:], a.System, org[:], a.ID[:], a.System, a.ID[:], a.ID[:])
	}
	if request != uuid.Nil {
		where += " AND r.id=?"
		args = append(args, request[:])
	}
	limit := 150
	if filter != nil && view == "personal" {
		limit = pageSize + 1
		if filter.State != "" {
			where += " AND " + requestState + "=?"
			args = append(args, filter.State)
		}
		if !anchor.At.IsZero() {
			where += " AND (r.created_at<? OR (r.created_at=? AND r.id>?))"
			args = append(args, anchor.At, anchor.At, anchor.After[:])
		}
	} else if filter != nil {
		where += ` AND (?='' OR r.kind=?) AND (?='' OR ` + requestState + `=?)
			AND (NOT ? OR (` + actionableStep + `)) AND (r.id>? OR (r.id=? AND CAST(s.side AS CHAR)>?))`
		args = append(args, filter.Kind, filter.Kind, filter.State, filter.State, filter.Actionable, anchor.After[:], anchor.After[:], anchor.Side)
		if filter.Search != "" {
			where += ` AND (EXISTS(SELECT 1 FROM login_identifier i WHERE i.name=? AND i.account_id=r.subject_id AND i.active_slot IS NOT NULL)
				OR (r.kind='register' AND r.subject_id IS NULL AND (BIN_TO_UUID(r.id)=? OR LOCATE(?,r.requested_display_name)>0)))`
			normalized := strings.ToLower(filter.Search)
			args = append(args, normalized, normalized, filter.Search)
		}
		if filter.Side != "" {
			where += ` AND s.side=?`
			args = append(args, filter.Side)
		}
		if !filter.From.IsZero() {
			where += ` AND r.created_at>=?`
			args = append(args, filter.From.UTC())
		}
		if !filter.To.IsZero() {
			where += ` AND r.created_at<=?`
			args = append(args, filter.To.UTC())
		}
		order, limit = "r.id,CAST(s.side AS CHAR)", pageSize+1
	}
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.target_org_id,r.kind,`+requestState+`,
		COALESCE(o.name,''),COALESCE(ac.display_name,r.requested_display_name,''),COALESCE(r.resolution_code,''),r.version,COALESCE(s.side,''),s.org_id,
		COALESCE(r.initiator_id=?,0),r.kind='bootstrap' AND COALESCE(r.subject_id=?,0) AND r.candidate_accepted_at IS NULL,
		r.candidate_accepted_at,COALESCE(s.decision,''),r.created_at,r.expires_at,
		CAST(GREATEST(IF(r.state='pending' AND r.expires_at<=UTC_TIMESTAMP(6),r.expires_at,r.created_at),
			COALESCE(r.resolved_at,r.created_at),COALESCE(r.candidate_accepted_at,r.created_at),
			COALESCE(s.decided_at,r.created_at),COALESCE((SELECT MAX(decided_at) FROM approval_step WHERE request_id=r.id AND ?),r.created_at)) AS DATETIME(6)),
		CAST(COALESCE(s.decided_at,r.resolved_at) AS DATETIME(6)),COALESCE(r.initiator_id=? OR r.subject_id=?,0),
		CASE WHEN ? OR r.subject_id=? THEN COALESCE(ac.login_name,'') ELSE '' END,
		CASE WHEN ? AND `+requestState+`='pending' THEN COALESCE((SELECT GROUP_CONCAT(CAST(side AS CHAR) ORDER BY side)
			FROM approval_step WHERE request_id=r.id AND decision IS NULL),'') ELSE '' END,ac.id,v.blob_id
		FROM approval_request r LEFT JOIN organization o ON o.id=r.target_org_id LEFT JOIN account ac ON ac.id=r.subject_id
		LEFT JOIN avatar v ON v.account_id=ac.id
		LEFT JOIN approval_step s `+join+` WHERE `+where+` ORDER BY `+order+` LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RequestView{}
	for rows.Next() {
		var r RequestView
		var pendingSides string
		if err := rows.Scan(&r.ID, &r.Target, &r.Kind, &r.State, &r.TargetName, &r.Applicant, &r.Reason, &r.Version, &r.Side, &r.StepOrg, &r.CanWithdraw, &r.CanAccept, &r.AcceptedAt, &r.Decision,
			&r.CreatedAt, &r.ExpiresAt, &r.UpdatedAt, &r.DecidedAt, &r.IsApplicant, &r.Login, &pendingSides, &r.avatarAccount, &r.avatarBlob); err != nil {
			return nil, err
		}
		if pendingSides != "" {
			r.PendingSides = strings.Split(pendingSides, ",")
		}
		r.CanDecide = r.State == "pending" && r.Side != "" && r.Decision == "" && (r.Kind != "bootstrap" || r.AcceptedAt != nil)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Service) memberAvatars(ctx context.Context, members []Member) {
	for i := range members {
		members[i].avatarAccount = members[i].ID
	}
	p.loadAvatars(ctx, len(members), func(i int) *AvatarPreview { return &members[i].AvatarPreview })
}

func (p *Service) ReadDuty(ctx context.Context, a session.Actor, org uuid.UUID) ([]Member, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT a.id,a.login_name,a.display_name,a.state,a.frozen,a.version,d.id,v.blob_id FROM admin_duty d JOIN account a ON a.id=d.account_id
		LEFT JOIN avatar v ON v.account_id=a.id
		WHERE d.org_id=? AND d.live_slot=1 AND (? OR EXISTS(SELECT 1 FROM admin_duty self WHERE self.account_id=? AND self.org_id=d.org_id AND self.live_slot=1))
		ORDER BY a.display_name,a.id LIMIT 100`, org[:], a.System, a.ID[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Login, &m.Display, &m.State, &m.Frozen, &m.Version, &m.Membership, &m.avatarBlob); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	p.memberAvatars(ctx, out)
	return out, nil
}

func (p *Service) BaseDirectory(ctx context.Context, a session.Actor) ([]organization.Organization, error) {
	rows, err := p.db.QueryContext(ctx, `WITH RECURSIVE available AS (
		SELECT id,parent_id,kind,name,state,version FROM organization WHERE state='active' AND kind='base'
			AND (? OR EXISTS(SELECT 1 FROM account a WHERE a.id=? AND (a.home_base_id=organization.id OR a.home_base_id IS NULL)))
		UNION ALL SELECT o.id,o.parent_id,o.kind,o.name,o.state,o.version FROM available b JOIN organization o ON o.parent_id=b.id WHERE o.state='active'
	) SELECT id,parent_id,kind,name,state,version FROM available ORDER BY name,id LIMIT 250`, a.System, a.ID[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return organization.Scan(rows)
}

func (p *Service) CheckOrganizationAccess(ctx context.Context, a session.Actor, org uuid.UUID) error {
	if a.System {
		return nil
	}
	var can bool
	err := p.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admin_duty WHERE org_id=? AND account_id=? AND live_slot=1)", org[:], a.ID[:]).Scan(&can)
	if err == nil && !can {
		return authenticator.ErrForbidden
	}
	return err
}
