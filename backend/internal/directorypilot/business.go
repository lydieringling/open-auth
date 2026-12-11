package directorypilot

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"open-auth/appdirectory"
)

func (p *Service) maintenance(w http.ResponseWriter, r *http.Request) (string, appdirectory.DirectoryStatus, bool) {
	current, ok := p.current(w, r)
	if !ok {
		return "", appdirectory.DirectoryStatus{}, false
	}
	if current.Kind != "maintenance" {
		fail(w, 403)
		return "", appdirectory.DirectoryStatus{}, false
	}
	return current.ID, current.policy, true
}

func (p *Service) commitPersonnel(w http.ResponseWriter, r *http.Request, tx *sql.Tx, policy appdirectory.DirectoryStatus, usesMirror bool) bool {
	if err := p.commitPolicy(r.Context(), tx, policy, usesMirror); err != nil {
		businessWriteFailure(w, err)
		return false
	}
	return true
}

func businessWriteFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errMappingPolicy):
		fail(w, 403)
	case errors.Is(err, errWritesPaused), errors.Is(err, errMirrorChanged):
		fail(w, 409)
	default:
		fail(w, 503)
	}
}

func (p *Service) projection(w http.ResponseWriter, r *http.Request) {
	_, status, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	if status.Permission != "mirror" || !status.Ready {
		fail(w, 409)
		return
	}
	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		fail(w, 503)
		return
	}
	defer tx.Rollback()
	reg := p.cfg.Registration.String()
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT active AND epoch=? FROM open_auth_directory_state WHERE registration_id=?`, status.Epoch.String(), reg).Scan(&active)
	if err != nil || !active {
		fail(w, 409)
		return
	}
	type projectedPerson struct {
		person
		appdirectory.PersonStatus
	}
	out := struct {
		People        []projectedPerson `json:"people"`
		Organizations uint64            `json:"organization_count"`
		Relationships uint64            `json:"relation_count"`
	}{People: []projectedPerson{}}
	err = tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM open_auth_directory_org WHERE registration_id=?),
		(SELECT COUNT(*) FROM open_auth_directory_relation WHERE registration_id=?)`, reg, reg).Scan(&out.Organizations, &out.Relationships)
	if err != nil {
		fail(w, 503)
		return
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.kind,m.display_name,m.issuer,m.subject,m.person_id,m.state,m.frozen FROM open_auth_directory_person m
		JOIN pilot_person a ON a.issuer=m.issuer AND a.subject=m.subject WHERE m.registration_id=? ORDER BY a.id LIMIT 1000`, reg)
	if err != nil {
		fail(w, 503)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item projectedPerson
		if err := rows.Scan(&item.ID, &item.Kind, &item.Name, &item.Issuer, &item.Subject, &item.PersonID, &item.State, &item.Frozen); err != nil {
			fail(w, 503)
			return
		}
		out.People = append(out.People, item)
	}
	if rows.Err() != nil || tx.Commit() != nil {
		fail(w, 503)
		return
	}
	reply(w, 200, out)
}

func label(name string) (string, bool) {
	name = strings.TrimSpace(name)
	return name, name != "" && utf8.RuneCountInString(name) <= 160
}

func (p *Service) organization(w http.ResponseWriter, r *http.Request) {
	_, policy, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	var in struct{ Name string }
	if !read(w, r, &in) {
		fail(w, 400)
		return
	}
	name, ok := label(in.Name)
	if !ok {
		fail(w, 400)
		return
	}
	id := uuid.NewString()
	ctx := r.Context()
	tx, err := p.businessWrite(ctx, policy, false)
	if err != nil {
		businessWriteFailure(w, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO pilot_org VALUES (?,?)", id, name); err != nil {
		fail(w, 503)
		return
	}
	if p.commitPersonnel(w, r, tx, policy, false) {
		reply(w, 201, map[string]string{"id": id})
	}
}

type newPerson struct {
	Name     string                 `json:"display_name"`
	Identity *appdirectory.Identity `json:"identity"`
	Login    string                 `json:"login"`
	Password string                 `json:"password"`
}

type verifiedPerson struct {
	person
	identity *appdirectory.Identity
	platform uuid.UUID
	login    *string
	hash     []byte
}

func (p *Service) preparePerson(ctx context.Context, in newPerson, policy appdirectory.DirectoryStatus) (verifiedPerson, error) {
	name, ok := label(in.Name)
	if !ok {
		return verifiedPerson{}, errors.New("invalid person")
	}
	out := verifiedPerson{person: person{ID: uuid.NewString(), Name: name, Kind: "unmapped"}, identity: in.Identity}
	switch {
	case in.Identity != nil:
		if in.Login != "" || in.Password != "" {
			return out, errors.New("invalid mapped personnel")
		}
		verified, err := p.verifyPerson(ctx, policy, *in.Identity)
		if err != nil {
			return out, err
		}
		out.Kind, out.platform = "mapped", verified.PersonID
	case policy.MappingMode == appdirectory.CompleteMapping:
		return out, errMappingPolicy
	case in.Login != "" || in.Password != "":
		if !validLogin(in.Login, in.Password) || policy.LocalAccounts != "unmapped" {
			return out, errors.New("local login unavailable")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if err != nil {
			return out, err
		}
		out.login, out.hash = &in.Login, hash
	}
	return out, nil
}

func (p *Service) addPeople(batch bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, policy, ok := p.maintenance(w, r)
		if !ok {
			return
		}
		var items []newPerson
		if batch {
			var input struct{ People []newPerson }
			if !read(w, r, &input) || len(input.People) == 0 || len(input.People) > 50 {
				fail(w, 400)
				return
			}
			items = input.People
		} else {
			var input newPerson
			if !read(w, r, &input) {
				fail(w, 400)
				return
			}
			items = []newPerson{input}
		}
		ctx := r.Context()
		values := make([]verifiedPerson, 0, len(items))
		usesMirror := false
		for _, item := range items {
			value, err := p.preparePerson(ctx, item, policy)
			if err != nil {
				fail(w, 403)
				return
			}
			values = append(values, value)
			usesMirror = usesMirror || (policy.Permission == "mirror" && value.identity != nil)
		}
		tx, err := p.businessWrite(ctx, policy, false)
		if err != nil {
			businessWriteFailure(w, err)
			return
		}
		defer tx.Rollback()
		out := make([]person, 0, len(items))
		for _, value := range values {
			var issuer, subject *string
			if value.identity != nil {
				issuer, subject = &value.identity.Issuer, &value.identity.Subject
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO pilot_person (id,kind,display_name,issuer,subject,platform_person_id,login,password_hash)
				VALUES (?,?,?,?,?,?,?,?)`, value.ID, value.Kind, value.Name, issuer, subject, platformID(value.platform), value.login, value.hash)
			if err != nil {
				fail(w, 409)
				return
			}
			out = append(out, value.person)
		}
		if !p.commitPersonnel(w, r, tx, policy, usesMirror) {
			return
		}
		if batch {
			reply(w, 201, out)
		} else {
			reply(w, 201, out[0])
		}
	}
}

func (p *Service) mapPerson(w http.ResponseWriter, r *http.Request) {
	actor, policy, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	if policy.MappingMode != appdirectory.PartialMapping {
		fail(w, 403)
		return
	}
	var in struct {
		Identity appdirectory.Identity
		Confirm  bool
	}
	if !read(w, r, &in) || !in.Confirm {
		fail(w, 400)
		return
	}
	ctx := r.Context()
	verified, err := p.verifyPerson(ctx, policy, in.Identity)
	if err != nil {
		fail(w, 403)
		return
	}
	tx, err := p.businessWrite(ctx, policy, true)
	if err != nil {
		businessWriteFailure(w, err)
		return
	}
	defer tx.Rollback()
	id := r.PathValue("id")
	result, err := tx.ExecContext(ctx, `UPDATE pilot_person SET kind='mapped',issuer=?,subject=?,platform_person_id=?,login=NULL,password_hash=NULL
		WHERE id=? AND (kind='unmapped' OR (kind='mapped' AND issuer=? AND subject=? AND platform_person_id IS NULL))`,
		in.Identity.Issuer, in.Identity.Subject, platformID(verified.PersonID), id, in.Identity.Issuer, in.Identity.Subject)
	if !oneRow(result, err) {
		fail(w, 409)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM pilot_session WHERE person_id=?", id); err != nil {
		fail(w, 503)
		return
	}
	if err := pilotAudit(ctx, tx, actor, id, "person_mapped", "allowed"); err != nil {
		fail(w, 503)
		return
	}
	if p.commitPersonnel(w, r, tx, policy, policy.Permission == "mirror") {
		reply(w, 200, map[string]string{"id": id})
	}
}

func oneRow(result sql.Result, err error) bool {
	if err != nil {
		return false
	}
	n, err := result.RowsAffected()
	return err == nil && n == 1
}

func (p *Service) disablePerson(w http.ResponseWriter, r *http.Request) {
	p.changePersonEnabled(w, r, false)
}

func (p *Service) enablePerson(w http.ResponseWriter, r *http.Request) {
	p.changePersonEnabled(w, r, true)
}

func (p *Service) changePersonEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	actor, policy, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := p.businessWrite(ctx, policy, !enabled)
	if err != nil {
		businessWriteFailure(w, err)
		return
	}
	defer tx.Rollback()
	id := r.PathValue("id")
	usesMirror := false
	if enabled {
		var kind string
		var verified bool
		var who appdirectory.Identity
		err := tx.QueryRowContext(ctx, `SELECT kind,platform_person_id IS NOT NULL,COALESCE(issuer,''),COALESCE(subject,'')
			FROM pilot_person WHERE id=? AND NOT enabled AND kind<>'maintenance'`, id).Scan(&kind, &verified, &who.Issuer, &who.Subject)
		if err != nil || (policy.MappingMode == appdirectory.CompleteMapping && (!verified || kind != "mapped")) {
			fail(w, 409)
			return
		}
		if kind == "mapped" && policy.Permission != "none" {
			if _, err := p.verifyPerson(ctx, policy, who); err != nil {
				fail(w, 403)
				return
			}
			usesMirror = policy.Permission == "mirror"
		}
	}
	result, err := tx.ExecContext(ctx, "UPDATE pilot_person SET enabled=? WHERE id=? AND kind<>'maintenance' AND enabled<>?", enabled, id, enabled)
	if !oneRow(result, err) {
		fail(w, 409)
		return
	}
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	if err := pilotAudit(ctx, tx, actor, id, "person_"+state, "allowed"); err != nil {
		fail(w, 503)
		return
	}
	if p.commitPersonnel(w, r, tx, policy, usesMirror) {
		reply(w, 200, map[string]string{"state": state})
	}
}

func (p *Service) relation(w http.ResponseWriter, r *http.Request) {
	_, policy, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	var in struct {
		Organization uuid.UUID `json:"organization_id"`
		Person       string    `json:"person_id"`
		Position     string    `json:"position"`
	}
	if !read(w, r, &in) {
		fail(w, 400)
		return
	}
	name, ok := label(in.Position)
	if !ok || in.Organization == uuid.Nil || in.Person == "" {
		fail(w, 400)
		return
	}
	ctx := r.Context()
	tx, err := p.businessWrite(ctx, policy, false)
	if err != nil {
		businessWriteFailure(w, err)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO pilot_relation (organization_id,person_id,position)
		SELECT ?,id,? FROM pilot_person WHERE id=? AND kind<>'maintenance' AND enabled
		AND (? OR (kind='mapped' AND platform_person_id IS NOT NULL))`, in.Organization.String(), name, in.Person,
		policy.MappingMode == appdirectory.PartialMapping)
	if !oneRow(result, err) {
		fail(w, 409)
		return
	}
	if p.commitPersonnel(w, r, tx, policy, false) {
		reply(w, 201, map[string]string{"organization_id": in.Organization.String(), "person_id": in.Person})
	}
}

func (p *Service) activity(w http.ResponseWriter, r *http.Request) {
	current, ok := p.current(w, r)
	if !ok {
		return
	}
	if current.Kind == "maintenance" {
		fail(w, 403)
		return
	}
	var in struct {
		Organization uuid.UUID `json:"organization_id"`
		Detail       string    `json:"detail"`
	}
	if !read(w, r, &in) {
		fail(w, 400)
		return
	}
	detail, ok := label(in.Detail)
	if !ok || in.Organization == uuid.Nil {
		fail(w, 400)
		return
	}
	ctx := r.Context()
	status, ok := p.activePolicy(ctx)
	if !ok {
		fail(w, 403)
		return
	}
	id := uuid.NewString()
	tx, err := p.businessWrite(ctx, status, false)
	if err != nil {
		businessWriteFailure(w, err)
		return
	}
	defer tx.Rollback()
	org := in.Organization.String()
	usesMirror := status.Permission == "mirror" && current.Kind == "mapped"
	if usesMirror {
		var local bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pilot_org WHERE id=?)", org).Scan(&local); err != nil {
			fail(w, 503)
			return
		}
		usesMirror = !local
	}
	if usesMirror {
		if current.admission == nil || !status.Ready {
			fail(w, 409)
			return
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO pilot_activity (id,person_id,organization_id,detail,occurred_at,
			directory_relation_id,directory_valid_from,directory_position_code,directory_position_version)
			SELECT ?,a.id,r.organization_id,?,UTC_TIMESTAMP(6),r.id,r.valid_from,r.position_code,r.position_version FROM open_auth_directory_relation r
			JOIN open_auth_directory_person m ON m.registration_id=r.registration_id AND m.issuer=r.issuer AND m.subject=r.subject
			JOIN open_auth_directory_state d ON d.registration_id=r.registration_id JOIN pilot_person a ON a.issuer=r.issuer AND a.subject=r.subject
			WHERE a.id=? AND a.enabled AND a.platform_person_id=m.person_id AND m.state='active' AND NOT m.frozen AND r.registration_id=? AND r.kind='membership'
				AND r.organization_id=? AND (r.valid_from IS NULL OR r.valid_from<=UTC_TIMESTAMP(6))
				AND d.active AND d.epoch=? AND d.scope_version=? AND d.recovery_generation=? AND d.fresh_at>=TIMESTAMPADD(SECOND,-30,UTC_TIMESTAMP(6))`,
			id, detail, current.ID, p.cfg.Registration.String(), org, status.Epoch.String(), status.ScopeVersion, status.Recovery)
		if !oneRow(result, err) {
			fail(w, 409)
			return
		}
	} else {
		result, err := tx.ExecContext(ctx, `INSERT INTO pilot_activity (id,person_id,organization_id,detail,occurred_at)
			SELECT ?,a.id,r.organization_id,?,UTC_TIMESTAMP(6) FROM pilot_relation r JOIN pilot_person a ON a.id=r.person_id
			WHERE r.person_id=? AND r.organization_id=? AND a.enabled AND a.kind=?
			AND (? OR (a.kind='mapped' AND a.platform_person_id IS NOT NULL))`, id, detail, current.ID, org, current.Kind,
			status.MappingMode == appdirectory.PartialMapping)
		if !oneRow(result, err) {
			fail(w, 403)
			return
		}
	}
	if p.commitPersonnel(w, r, tx, status, usesMirror) {
		reply(w, 201, map[string]string{"id": id})
	}
}

func (p *Service) activities(w http.ResponseWriter, r *http.Request) {
	current, ok := p.current(w, r)
	if !ok {
		return
	}
	if current.Kind == "maintenance" {
		fail(w, 403)
		return
	}
	ctx := r.Context()
	zone := time.UTC
	if current.admission != nil {
		zone = p.subjectTimeZone(ctx, current.admission.Subject)
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,organization_id,detail,occurred_at,directory_relation_id,directory_valid_from,
		directory_position_code,directory_position_version FROM pilot_activity WHERE person_id=? ORDER BY occurred_at,id LIMIT 100`, current.ID)
	if err != nil {
		fail(w, 503)
		return
	}
	defer rows.Close()
	type entry struct {
		ID, Organization, Detail string
		OccurredAt               time.Time  `json:"occurred_at"`
		LocalTime                string     `json:"local_time"`
		TimeZone                 string     `json:"time_zone"`
		Relation                 *string    `json:"directory_relation_id,omitempty"`
		ValidFrom                *time.Time `json:"directory_valid_from,omitempty"`
		Position                 *string    `json:"directory_position_code,omitempty"`
		PositionVersion          *uint64    `json:"directory_position_version,omitempty"`
	}
	out := []entry{}
	for rows.Next() {
		var item entry
		if err := rows.Scan(&item.ID, &item.Organization, &item.Detail, &item.OccurredAt, &item.Relation,
			&item.ValidFrom, &item.Position, &item.PositionVersion); err != nil {
			fail(w, 503)
			return
		}
		item.LocalTime, item.TimeZone = item.OccurredAt.In(zone).Format(time.RFC3339), zone.String()
		out = append(out, item)
	}
	if rows.Err() != nil {
		fail(w, 503)
		return
	}
	reply(w, 200, out)
}
