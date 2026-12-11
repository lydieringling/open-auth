package directorypilot

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"open-auth/appdirectory"
)

var errWritesPaused = errors.New("mapping transition has paused business writes")
var errMappingPolicy = errors.New("registration mapping configuration changed")
var errMirrorChanged = errors.New("directory mirror changed or is unavailable")

// Every instance uses the same row before modifying policy-dependent business
// data. A pause acquires this lock after all earlier writes have committed.
func (p *Service) businessWrite(ctx context.Context, policy appdirectory.DirectoryStatus, remediation bool) (*sql.Tx, error) {
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	var paused bool
	var reviewed sql.Null[uint64]
	err = tx.QueryRowContext(ctx, "SELECT writes_paused,reviewed_version FROM pilot_config WHERE singleton=1 FOR UPDATE").
		Scan(&paused, &reviewed)
	if err == nil && paused {
		switch {
		case policy.LocalAccounts == "disabled" && canResumeComplete(policy, reviewed):
			if _, err = tx.ExecContext(ctx, "UPDATE pilot_config SET writes_paused=FALSE,reviewed_version=NULL WHERE singleton=1"); err == nil {
				err = pilotAudit(ctx, tx, "", "", "mapping_resume", "allowed")
			}
		case !remediation || reviewed.Valid:
			err = errWritesPaused
		}
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func canResumeComplete(policy appdirectory.DirectoryStatus, reviewed sql.Null[uint64]) bool {
	return policy.MappingMode == appdirectory.CompleteMapping && reviewed.Valid &&
		policy.ScopeVersion > reviewed.V && (policy.Permission != "mirror" || policy.Ready)
}

func (p *Service) commitPolicy(ctx context.Context, tx *sql.Tx, initial appdirectory.DirectoryStatus, usesMirror bool) error {
	if usesMirror {
		// Keep the installed generation stable through the business commit.
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT active AND epoch=? AND scope_version=? AND recovery_generation=?
			FROM open_auth_directory_state WHERE registration_id=? FOR SHARE`, initial.Epoch.String(),
			initial.ScopeVersion, initial.Recovery, p.cfg.Registration.String()).Scan(&active)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !active {
			return errMirrorChanged
		}
	}
	policy, ok := p.activePolicy(ctx)
	if !ok || policy.ScopeVersion != initial.ScopeVersion {
		return errMappingPolicy
	}
	if usesMirror && (policy.Permission != "mirror" || !policy.Ready || policy.Epoch != initial.Epoch || policy.Recovery != initial.Recovery) {
		return errMirrorChanged
	}
	return tx.Commit()
}

func (p *Service) verifyPerson(ctx context.Context, policy appdirectory.DirectoryStatus, who appdirectory.Identity) (appdirectory.PersonStatus, error) {
	switch policy.Permission {
	case "lookup":
		person, err := p.directory.Lookup(ctx, who)
		if err == nil && person.PersonID == uuid.Nil {
			return person, errMappingPolicy
		}
		return person, err
	case "mirror":
		out := appdirectory.PersonStatus{Identity: who}
		if !policy.Ready {
			return out, errMappingPolicy
		}
		err := p.db.QueryRowContext(ctx, `SELECT m.person_id,m.state,m.frozen FROM open_auth_directory_person m
			JOIN open_auth_directory_state d ON d.registration_id=m.registration_id
			WHERE m.registration_id=? AND d.active AND d.epoch=? AND d.scope_version=? AND d.recovery_generation=?
			AND d.fresh_at>=TIMESTAMPADD(SECOND,-30,UTC_TIMESTAMP(6)) AND m.issuer=? AND m.subject=? AND m.person_id IS NOT NULL`,
			p.cfg.Registration.String(), policy.Epoch.String(), policy.ScopeVersion, policy.Recovery, who.Issuer, who.Subject).
			Scan(&out.PersonID, &out.State, &out.Frozen)
		return out, err
	default:
		return appdirectory.PersonStatus{}, errMappingPolicy
	}
}

func platformID(id uuid.UUID) *string {
	if id == uuid.Nil {
		return nil
	}
	text := id.String()
	return &text
}

func (p *Service) mappingTransition(w http.ResponseWriter, r *http.Request) {
	actor, initial, ok := p.maintenance(w, r)
	if !ok {
		return
	}
	var input struct {
		Action string `json:"action"`
	}
	if !read(w, r, &input) {
		fail(w, 400)
		return
	}
	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		fail(w, 503)
		return
	}
	defer tx.Rollback()
	var paused bool
	var reviewed sql.Null[uint64]
	if err := tx.QueryRowContext(ctx, "SELECT writes_paused,reviewed_version FROM pilot_config WHERE singleton=1 FOR UPDATE").
		Scan(&paused, &reviewed); err != nil {
		fail(w, 503)
		return
	}
	status, ok := p.activePolicy(ctx)
	if !ok || initial.ScopeVersion != status.ScopeVersion {
		fail(w, 409)
		return
	}
	switch input.Action {
	case "pause":
		if status.MappingMode != appdirectory.PartialMapping {
			fail(w, 409)
			return
		}
		paused = true
	case "confirm":
		var unmapped int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pilot_person WHERE enabled AND kind<>'maintenance'
			AND (kind<>'mapped' OR platform_person_id IS NULL)`).Scan(&unmapped); err != nil {
			fail(w, 503)
			return
		}
		if !paused || status.MappingMode != appdirectory.PartialMapping || unmapped != 0 {
			reply(w, 409, map[string]int{"unverified_personnel": unmapped})
			return
		}
		reviewed = sql.Null[uint64]{V: status.ScopeVersion, Valid: true}
	case "resume":
		if status.MappingMode == appdirectory.PartialMapping {
			if err := p.directory.ConfirmMappingReview(ctx, status.ScopeVersion, false); err != nil {
				fail(w, 409)
				return
			}
		} else if paused && !canResumeComplete(status, reviewed) {
			fail(w, 409)
			return
		}
		paused, reviewed = false, sql.Null[uint64]{}
	default:
		fail(w, 400)
		return
	}
	if _, err := tx.ExecContext(ctx, "UPDATE pilot_config SET writes_paused=?,reviewed_version=? WHERE singleton=1", paused, reviewed); err != nil {
		fail(w, 503)
		return
	}
	if err := pilotAudit(ctx, tx, actor, "", "mapping_"+input.Action, "allowed"); err != nil {
		fail(w, 503)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 503)
		return
	}
	if input.Action == "confirm" {
		if err := p.publishMappingReview(ctx, status.ScopeVersion); err != nil {
			fail(w, 409)
			return
		}
	}
	reply(w, 200, map[string]any{"writes_paused": paused, "scope_version": status.ScopeVersion})
}

func (p *Service) publishMappingReview(ctx context.Context, version uint64) error {
	// Publish only after the local review is durable. Reacquire the same
	// lock to exclude a concurrent cancellation while sending the review.
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prepared bool
	if err := tx.QueryRowContext(ctx, "SELECT writes_paused AND reviewed_version<=>? FROM pilot_config WHERE singleton=1 FOR UPDATE",
		version).Scan(&prepared); err != nil {
		return err
	}
	if !prepared {
		return errMappingPolicy
	}
	return p.directory.ConfirmMappingReview(ctx, version, true)
}
