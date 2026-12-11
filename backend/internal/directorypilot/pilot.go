// Package directorypilot implements the two independent sample relying parties.
package directorypilot

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"open-auth/appdirectory"
	"open-auth/appinbox"
)

const (
	Administrative = "administrative"
	Production     = "production"
)

type Config struct {
	Origin, Issuer, Preset, Instance   string
	Registration                       uuid.UUID
	ClientID, ClientSecret, Credential string
	Maintainer, MaintainerPassword     string
}

type Service struct {
	cfg       Config
	db        *sql.DB
	http      *http.Client
	directory *appdirectory.Consumer
	inbox     *appinbox.Consumer
	oauth     oauth2.Config
	verify    *oidc.IDTokenVerifier
	dummyHash []byte
}

func New(ctx context.Context, db *sql.DB, client *http.Client, cfg Config) (*Service, error) {
	origin, err := url.Parse(cfg.Origin)
	if err != nil || origin.Hostname() == "" || origin.Path != "" || origin.RawQuery != "" || origin.User != nil || origin.Fragment != "" ||
		(origin.Scheme != "https" && origin.Scheme != "http") ||
		!validLogin(cfg.Maintainer, cfg.MaintainerPassword) || cfg.Instance == "" {
		return nil, errors.New("invalid pilot configuration")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	backend := *client
	backend.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client = &backend
	directory, err := appdirectory.New(db, client, cfg.Issuer, cfg.Registration, cfg.Credential)
	if err != nil {
		return nil, err
	}
	if _, err := directory.Status(ctx); err != nil {
		return nil, err
	}
	inbox, err := appinbox.New(db, client, cfg.Issuer, cfg.Registration.String(), cfg.Credential)
	if err != nil {
		return nil, err
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), cfg.Issuer)
	if err != nil {
		return nil, err
	}
	p := &Service{cfg: cfg, db: db, http: client, directory: directory, inbox: inbox,
		oauth: oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: cfg.Origin + "/callback",
			Endpoint: provider.Endpoint(), Scopes: []string{"openid"}}, verify: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID})}
	return p, p.initialize(ctx)
}

func (p *Service) initialize(ctx context.Context) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(p.cfg.MaintainerPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	p.dummyHash = hash
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO pilot_config (singleton,registration_id) VALUES (1,?) ON DUPLICATE KEY UPDATE singleton=singleton`,
		p.cfg.Registration.String()); err != nil {
		return err
	}
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT registration_id FROM pilot_config WHERE singleton=1 FOR UPDATE").Scan(&id); err != nil {
		return err
	}
	if id != p.cfg.Registration.String() {
		return errors.New("pilot database belongs to a different registration")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO pilot_person (id,kind,display_name,login,password_hash)
		VALUES (?,'maintenance','Maintenance',?,?) ON DUPLICATE KEY UPDATE id=id`, uuid.NewString(), p.cfg.Maintainer, hash); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Service) SyncSafety(ctx context.Context) error {
	return p.inbox.Sync(ctx, p.cfg.Instance)
}

func (p *Service) SyncDirectory(ctx context.Context) error {
	if err := p.directory.Sync(ctx); err != nil {
		return err
	}
	status, err := p.directory.Status(ctx)
	if err != nil {
		return err
	}
	if status.Permission != "mirror" || !status.Ready || status.State != "active" {
		return nil
	}
	tx, err := p.businessWrite(ctx, status, false)
	if errors.Is(err, errWritesPaused) {
		return nil
	}
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Reserve stable local personnel keys before any OIDC login. Removing the
	// projection leaves these keys available to historical business records.
	_, err = tx.ExecContext(ctx, `INSERT INTO pilot_person (id,kind,display_name,issuer,subject,platform_person_id)
		SELECT SHA2(CONCAT(LENGTH(p.issuer),':',p.issuer,p.subject),256),'mapped','',p.issuer,p.subject,p.person_id
		FROM open_auth_directory_person p JOIN open_auth_directory_state d ON d.registration_id=p.registration_id
		WHERE p.registration_id=? AND d.active AND d.epoch=? AND d.scope_version=? AND d.recovery_generation=? AND p.person_id IS NOT NULL
		ON DUPLICATE KEY UPDATE platform_person_id=IF(pilot_person.issuer=p.issuer AND pilot_person.subject=p.subject,
			COALESCE(pilot_person.platform_person_id,p.person_id),pilot_person.platform_person_id)`,
		p.cfg.Registration.String(), status.Epoch.String(), status.ScopeVersion, status.Recovery)
	if err != nil {
		return err
	}
	return p.commitPolicy(ctx, tx, status, true)
}

func (p *Service) activePolicy(ctx context.Context) (appdirectory.DirectoryStatus, bool) {
	status, err := p.directory.Status(ctx)
	return status, err == nil && status.State == "active"
}

func (p *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", p.start)
	mux.HandleFunc("GET /callback", p.callback)
	mux.HandleFunc("POST /local/login", p.localLogin)
	mux.HandleFunc("POST /session/renew", p.renew)
	mux.HandleFunc("GET /protected", p.protected)
	mux.HandleFunc("GET /ops/projection", p.projection)
	mux.HandleFunc("POST /organizations", p.organization)
	mux.HandleFunc("POST /personnel", p.addPeople(false))
	mux.HandleFunc("POST /personnel/import", p.addPeople(true))
	mux.HandleFunc("POST /personnel/{id}/map", p.mapPerson)
	mux.HandleFunc("POST /personnel/{id}/disable", p.disablePerson)
	mux.HandleFunc("POST /personnel/{id}/enable", p.enablePerson)
	mux.HandleFunc("POST /ops/mapping-transition", p.mappingTransition)
	mux.HandleFunc("POST /relations", p.relation)
	mux.HandleFunc("POST /activities", p.activity)
	mux.HandleFunc("GET /activities", p.activities)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodPost && r.Header.Get("Origin") != p.cfg.Origin {
			fail(w, http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func read(w http.ResponseWriter, r *http.Request, out any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(out) == nil && decoder.Decode(new(any)) == io.EOF
}

func reply(w http.ResponseWriter, status int, out any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

func fail(w http.ResponseWriter, status int) {
	reply(w, status, map[string]string{"error": http.StatusText(status)})
}

func (p *Service) call(ctx context.Context, path string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.Issuer+"/v2/application"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.cfg.Credential)
	req.Header.Set("Idempotency-Key", uuid.NewString())
	res, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("platform refused the application request")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

func (p *Service) subjectTimeZone(ctx context.Context, subject string) *time.Location {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.Issuer+"/v2/application/subjects/"+url.PathEscape(subject), nil)
	if err != nil {
		return time.UTC
	}
	req.Header.Set("Authorization", "Bearer "+p.cfg.Credential)
	res, err := p.http.Do(req)
	if err != nil {
		return time.UTC
	}
	defer res.Body.Close()
	var out struct {
		TimeZone string `json:"time_zone"`
	}
	if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&out) == nil && out.TimeZone != "" {
		if zone, err := time.LoadLocation(out.TimeZone); err == nil {
			return zone
		}
	}
	return time.UTC
}
