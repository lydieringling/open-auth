package application

import (
	"context"
	"database/sql"
	"net/url"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/entitlement"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/imageasset"
)

type PersonalApplication struct {
	ID                uuid.UUID                   `json:"id"`
	Base              uuid.UUID                   `json:"base_id"`
	BaseName          string                      `json:"base_name"`
	Name              string                      `json:"name"`
	EntryURL          string                      `json:"entry_url,omitempty"`
	State             string                      `json:"state"`
	SessionPolicy     authenticator.SessionPolicy `json:"session_policy"`
	Available         bool                        `json:"available"`
	QuickLogin        bool                        `json:"quick_login"`
	BaseMember        bool                        `json:"base_member"`
	BaseDuty          bool                        `json:"base_duty"`
	Sources           []PersonalSource            `json:"sources"`
	HasLogo           bool                        `json:"has_logo,omitempty"`
	BrandingVersion   uint64                      `json:"branding_version,string"`
	UnavailableReason string                      `json:"unavailable_reason,omitempty"`
}

type PersonalSource struct {
	ID           uuid.UUID `json:"id"`
	Kind         string    `json:"kind"`
	Organization string    `json:"organization"`
}

// Only expose the site root. Callback paths and launch parameters are not public links.
func applicationRoot(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}).String()
}

func (p *Service) PersonalApplications(ctx context.Context, a session.Actor) ([]PersonalApplication, error) {
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return nil, err
	}
	scope, args, err := personalApplicationScope(ctx, tx, a, uuid.Nil)
	if err != nil {
		return nil, err
	}
	const columns = `SELECT r.id,r.base_id,r.base_name,r.name,r.state,r.available,r.available AND r.has_launch,
		r.base_member,r.base_duty,r.branding_version,EXISTS(SELECT 1 FROM app_logo l WHERE l.registration_id=r.id),
		CASE WHEN NOT r.available AND r.state='paused' THEN 'registration_paused' ELSE '' END,r.session_policy,r.entry_source,`
	from := `g.id,COALESCE(g.kind,''),COALESCE(g.name,'') FROM visible_applications r
		LEFT JOIN grants g ON g.registration_id=r.id ORDER BY r.name,r.id,g.name,g.id`
	if a.CrossBase {
		from = `NULL,'','' FROM visible_applications r ORDER BY r.base_name,r.base_id,r.name,r.id`
	}
	rows, err := tx.QueryContext(ctx, scope+columns+from, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PersonalApplication{}
	for rows.Next() {
		var app PersonalApplication
		var source PersonalSource
		var entry string
		if err := rows.Scan(&app.ID, &app.Base, &app.BaseName, &app.Name, &app.State, &app.Available, &app.QuickLogin, &app.BaseMember, &app.BaseDuty,
			&app.BrandingVersion, &app.HasLogo, &app.UnavailableReason, &app.SessionPolicy, &entry,
			&source.ID, &source.Kind, &source.Organization); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != app.ID {
			app.EntryURL = applicationRoot(entry)
			app.Sources = []PersonalSource{}
			out = append(out, app)
		}
		if source.ID != uuid.Nil {
			last := &out[len(out)-1]
			last.Sources = append(last.Sources, source)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, tx.Commit()
}

// personalApplicationScope provides the same visibility projection to the list and individual Logo reads.
func personalApplicationScope(ctx context.Context, tx *sql.Tx, a session.Actor, id uuid.UUID) (string, []any, error) {
	var match string
	var matchArgs []any
	if id != uuid.Nil {
		match = ` AND r.id=?`
		matchArgs = []any{id[:]}
	}
	if a.CrossBase {
		return `WITH visible_applications AS (
			SELECT r.id,r.base_id,o.name AS base_name,r.name,r.state,r.branding_version,r.session_policy,COALESCE(r.launch_uri,c.redirect_uri) AS entry_source,
				TRUE AS available,r.launch_uri IS NOT NULL AS has_launch,FALSE AS base_member,FALSE AS base_duty
			FROM app_registration r JOIN organization o ON o.id=r.base_id JOIN oidc_client c ON c.registration_id=r.id
			WHERE c.enabled AND ` + entitlement.RegistrationAvailable + match + `) `, matchArgs, nil
	}

	sources := entitlement.EffectiveSources
	sourceScope := id
	if id == uuid.Nil {
		if err := tx.QueryRowContext(ctx, "SELECT home_base_id FROM account WHERE id=?", a.ID[:]).Scan(&sourceScope); err != nil {
			return "", nil, err
		}
		sources = entitlement.EffectiveBaseSources
	}
	args := append([]any{sourceScope[:], a.ID[:], a.ID[:]}, matchArgs...)
	return sources + `, grants AS (
		SELECT s.registration_id,s.id,s.kind,g.name FROM live s
		JOIN membership m ON ` + entitlement.GrantedUse + ` JOIN organization g ON g.id=s.holder_org_id WHERE m.account_id=?
	), applications AS (
		SELECT r.id,r.base_id,o.name AS base_name,r.name,r.state,r.branding_version,r.session_policy,COALESCE(r.launch_uri,c.redirect_uri) AS entry_source,
			COALESCE((` + entitlement.RegistrationAvailable + `) AND c.enabled,FALSE) AS available,r.launch_uri IS NOT NULL AS has_launch,
			` + entitlement.BaseMember + ` AS base_member,` + entitlement.BaseDuty + ` AS base_duty
		FROM account a JOIN organization o ON o.id=a.home_base_id JOIN app_registration r ON r.base_id=o.id
		JOIN oidc_client c ON c.registration_id=r.id WHERE a.id=? AND r.state<>'closed'` + match + `
	), visible_applications AS (
		SELECT r.* FROM applications r WHERE r.base_member OR r.base_duty
			OR EXISTS(SELECT 1 FROM grants g WHERE g.registration_id=r.id)
	) `, args, nil
}

func (p *Service) PersonalLogo(ctx context.Context, a session.Actor, id uuid.UUID) (imageasset.Image, error) {
	var img imageasset.Image
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return img, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return img, err
	}
	scope, args, err := personalApplicationScope(ctx, tx, a, id)
	if err != nil {
		return img, err
	}
	err = tx.QueryRowContext(ctx, scope+`SELECT l.media_type,l.image_bytes FROM visible_applications r
		JOIN app_logo l ON l.registration_id=r.id WHERE r.id=?`, append(args, id[:])...).Scan(&img.MediaType, &img.Bytes)
	if err != nil {
		return img, operation.DomainError(err)
	}
	if err := dbx.AuditRead(ctx, tx, a.ID, uuid.Nil, a.ID, id, "branding_personal"); err != nil {
		return img, err
	}
	return img, tx.Commit()
}
