package access

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

var ErrAppCredential = authenticator.ErrAppCredential

type Admission struct {
	Kind           string                      `json:"account_kind"`
	Issuer         string                      `json:"issuer"`
	Subject        string                      `json:"sub"`
	RegistrationID string                      `json:"registration_id"`
	SessionPolicy  authenticator.SessionPolicy `json:"session_policy"`
	StreamEpoch    string                      `json:"stream_epoch"`
	Sequence       uint64                      `json:"admitted_seq,string"`
	Reference      string                      `json:"admission_ref"`
	ConfirmedAt    time.Time                   `json:"confirmed_at"`
	ExpiresAt      time.Time                   `json:"expires_at"`
	DisplayName    string                      `json:"display_name,omitempty"`
}

const autonomousAdmissionTTL = 120

func (g *Gate) UserInfo(ctx context.Context, access string) (string, error) {
	result, err := g.access(ctx, "", access, "", "", 0)
	return result.Subject, err
}

func (g *Gate) Admit(ctx context.Context, credential, access, key string, seconds uint32, policy authenticator.SessionPolicy) (Admission, error) {
	if !operation.ValidKey(key) {
		return Admission{}, engine.ErrInput
	}
	policy = policy.DefaultManaged()
	switch policy {
	case authenticator.ManagedSessions:
		if seconds > 43200 {
			return Admission{}, engine.ErrInput
		}
		if seconds == 0 {
			seconds = 43200
		}
	case authenticator.AutonomousSessions:
		if seconds != 0 && seconds != autonomousAdmissionTTL {
			return Admission{}, engine.ErrInput
		}
		seconds = autonomousAdmissionTTL
	default:
		return Admission{}, engine.ErrInput
	}
	return g.access(ctx, credential, access, policy, key, seconds)
}

func (g *Gate) access(ctx context.Context, credential, raw string, requested authenticator.SessionPolicy, key string, seconds uint32) (Admission, error) {
	admit := requested != ""
	var result Admission
	tx, err := dbx.Begin(ctx, g.authority.DB)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var registration uuid.UUID
	if admit {
		registration, err = g.appCredential(ctx, tx, credential)
		if err != nil {
			return result, err
		}
	}
	b, err := g.engine.AccessEvidence(ctx, tx, raw)
	if err != nil {
		if admit && errors.Is(err, engine.ErrGrant) {
			return result, authenticator.ErrUserProof
		}
		return result, err
	}
	dbx.RequestAudit(ctx).Subject = b.AccountID
	if admit && registration != b.RegistrationID {
		return result, deny(ctx, tx, b, "admit")
	}
	p, err := g.lockPolicy(ctx, tx, b)
	if err != nil {
		return result, err
	}
	if admit {
		current, err := g.appCredential(ctx, tx, credential)
		if err != nil || current != registration {
			if err == nil {
				err = ErrAppCredential
			}
			return result, err
		}
		if requested != p.sessionPolicy {
			return result, authenticator.ErrSessionPolicyMismatch
		}
	}
	issuance, err := uuid.Parse(b.ID)
	if err != nil {
		return result, err
	}
	b, err = g.engine.Evidence(ctx, tx, issuance)
	if err != nil {
		return result, err
	}
	row, err := getBinding(ctx, tx, issuance)
	if err != nil {
		return result, err
	}
	if !g.keys.Matches(row.accessVersion, row.access, "platform-access", raw) || !b.AccessExpiresAt.After(time.Now()) {
		return result, deny(ctx, tx, b, "access")
	}
	var found bool
	hash := sha256.Sum256([]byte(issuance.String() + "/" + strconv.FormatUint(uint64(seconds), 10)))
	action := "access"
	if requested == authenticator.AutonomousSessions {
		action = "autonomous_admit"
		// Authenticate the original proof and recover a committed decision
		// before checking eligibility for a new request.
		result, found, err = g.priorAdmission(ctx, tx, b, p, key, hash)
		if found {
			action = "autonomous_admit_retry"
		}
		if !found && err == nil && b.PreviousIssuanceID != uuid.Nil {
			return Admission{}, authenticator.ErrUserProof
		}
	}
	if err != nil {
		return Admission{}, err
	}
	if !found {
		if !p.acceptsBinding(row, b) {
			return Admission{}, deny(ctx, tx, b, action)
		}
		if requested == authenticator.ManagedSessions {
			result, found, err = g.priorAdmission(ctx, tx, b, p, key, hash)
		}
		if admit && !found && err == nil {
			result, err = g.createAdmission(ctx, tx, b, p, issuance, key, seconds, hash)
		}
	}
	if err != nil {
		return Admission{}, err
	}
	if admit {
		if err := admissionName(ctx, tx, b.RegistrationID, b.AccountID, &result); err != nil {
			return Admission{}, err
		}
		if !p.accountActive || !p.eligible {
			result.DisplayName = ""
		}
	}
	if !admit {
		result.Issuer, result.Subject = b.Issuer, b.Subject
	}
	if err := dbx.Audit(ctx, tx, b.AccountID, b.RegistrationID, action, "success", "OK"); err != nil {
		return Admission{}, err
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, err
	}
	return result, nil
}

func admissionName(ctx context.Context, tx *sql.Tx, registration, account uuid.UUID, out *Admission) error {
	return tx.QueryRowContext(ctx, `SELECT a.kind,IF(r.sync_display_name,a.display_name,'') FROM app_registration r JOIN account a ON a.id=?
		WHERE r.id=?`, account[:], registration[:]).Scan(&out.Kind, &out.DisplayName)
}

func (g *Gate) appCredential(ctx context.Context, tx *sql.Tx, raw string) (uuid.UUID, error) {
	return application.CredentialRegistration(ctx, tx, g.keys, raw)
}

func (g *Gate) createAdmission(ctx context.Context, tx *sql.Tx, b engine.BindingEvidence, p currentPolicy, issuance uuid.UUID, key string, seconds uint32, hash [32]byte) (Admission, error) {
	if p.sessionPolicy == authenticator.AutonomousSessions {
		var used bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admission WHERE issuance_id=?)", issuance[:]).Scan(&used); err != nil {
			return Admission{}, err
		}
		if used {
			return Admission{}, authenticator.ErrIdempotency
		}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	result := Admission{Issuer: b.Issuer, Subject: b.Subject, RegistrationID: b.RegistrationID.String(),
		SessionPolicy: p.sessionPolicy, StreamEpoch: p.stream.String(), Sequence: p.sequence,
		ConfirmedAt: now, ExpiresAt: now.Add(time.Duration(seconds) * time.Second)}
	id := uuid.New()
	result.Reference = g.newDerivedRef(id)
	fingerprint := g.keys.Make("admission-reference", result.Reference)
	_, err := tx.ExecContext(ctx, `INSERT INTO admission (id,fingerprint_version,ref_digest,registration_id,account_id,
		issuance_id,recovery_generation,stream_epoch,admitted_seq,confirmed_at,expires_at,idem_key,request_hash,derived_reference)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,TRUE)`,
		id[:], fingerprint.Version, fingerprint.Digest[:], b.RegistrationID[:], b.AccountID[:], issuance[:],
		b.RecoveryGeneration, p.stream[:], p.sequence, now, result.ExpiresAt, key, hash[:])
	if err != nil {
		return Admission{}, err
	}
	changed, err := tx.ExecContext(ctx, `UPDATE app_subject SET first_admitted_at=?
 WHERE registration_id=? AND account_id=? AND first_admitted_at IS NULL`, now, b.RegistrationID[:], b.AccountID[:])
	if err == nil {
		n, e := changed.RowsAffected()
		if e != nil {
			return Admission{}, e
		}
		if n > 0 {
			err = memberfeed.Refresh(ctx, tx, b.RegistrationID, b.AccountID, true)
		}
	}
	return result, err
}

func (g *Gate) newDerivedRef(id uuid.UUID) string {
	fp := g.keys.Make("admission-reference-material", id.String())
	raw, _ := g.keys.Derive(fp.Version, "admission-reference-material", id.String())
	return raw
}

func (g *Gate) priorAdmission(ctx context.Context, tx *sql.Tx, b engine.BindingEvidence, p currentPolicy, key string, hash [32]byte) (Admission, bool, error) {
	var out Admission
	var id, epoch uuid.UUID
	var version uint16
	var generation uint64
	var prior []byte
	err := tx.QueryRowContext(ctx, `SELECT id,fingerprint_version,request_hash,stream_epoch,recovery_generation,admitted_seq,confirmed_at,expires_at
		FROM admission WHERE registration_id=? AND idem_key=?`, b.RegistrationID[:], key).
		Scan(&id, &version, &prior, &epoch, &generation, &out.Sequence, &out.ConfirmedAt, &out.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if string(prior) != string(hash[:]) {
		return out, true, authenticator.ErrIdempotency
	}
	if epoch != p.stream || generation != b.CurrentGeneration || !out.ExpiresAt.After(time.Now()) ||
		(p.sessionPolicy == authenticator.ManagedSessions && out.Sequence < p.cutoff) {
		return out, true, engine.ErrGrant
	}
	var available bool
	out.Reference, available = g.keys.Derive(version, "admission-reference-material", id.String())
	if !available {
		return Admission{}, true, engine.ErrGrant
	}
	out.Issuer, out.Subject, out.RegistrationID, out.StreamEpoch = b.Issuer, b.Subject, b.RegistrationID.String(), epoch.String()
	out.SessionPolicy = p.sessionPolicy
	return out, true, nil
}
