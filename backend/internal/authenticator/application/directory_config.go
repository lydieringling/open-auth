package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"open-auth/appdirectory"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type DirectoryPolicy = appdirectory.DirectoryPolicy

type DirectoryConfig struct {
	DirectoryPolicy
	Roots   []uuid.UUID `json:"root_ids"`
	Duties  bool        `json:"include_duties"`
	Display bool        `json:"include_display_name"`
}

type DirectoryConfiguration struct {
	DirectoryConfig
	Version     uint64 `json:"expected_version,string"`
	Reason      string `json:"reason"`
	TreeVersion string `json:"sharing_tree_version,omitempty"`
}

type DirectoryStatus = appdirectory.DirectoryStatus

type DirectoryAdminView struct {
	DirectoryStatus
	Roots   []uuid.UUID `json:"root_ids"`
	Duties  bool        `json:"include_duties"`
	Display bool        `json:"include_display_name"`

	MappingReady bool    `json:"mapping_ready"`
	Snapshot     *uint64 `json:"snapshot_watermark,string,omitempty"`
	SourceAck    uint64  `json:"source_ack,string"`
	Pending      uint64  `json:"source_pending,string"`
	LagSeconds   int64   `json:"lag_seconds"`
}

type directoryState struct {
	DirectoryStatus
	roots                                           []uuid.UUID
	duties                                          bool
	display                                         bool
	reviewVersion, reviewCredential, reviewRecovery sql.Null[uint64]
	sourceAck                                       uint64
	sourceHigh                                      uint64
	sourceFloor                                     uint64
	storedRecovery                                  uint64
}

func initializeDirectory(ctx context.Context, tx *sql.Tx, id uuid.UUID, mode string, policy authenticator.SessionPolicy) error {
	local := "disabled"
	if mode == appdirectory.CompleteMapping {
		local = "maintenance"
	}
	if policy == authenticator.AutonomousSessions {
		local = "all"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO app_directory (registration_id,mapping_mode,root_ids,local_accounts,epoch)
		VALUES (?,?,JSON_ARRAY(),?,?)`, id[:], mode, local, uuid.Nil[:])
	return err
}

func (p *Service) ConfigureDirectory(ctx context.Context, a session.Actor, id uuid.UUID, key string, in DirectoryConfiguration) (operation.Result, error) {
	if !a.System {
		return operation.Result{}, authenticator.ErrForbidden
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if id == uuid.Nil || in.Version == 0 || !operation.ValidReason(in.Reason) || !in.DirectoryConfig.valid() {
		return operation.Result{}, engine.ErrInput
	}
	in.Roots = append([]uuid.UUID{}, in.Roots...)
	slices.SortFunc(in.Roots, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if len(slices.Compact(slices.Clone(in.Roots))) != len(in.Roots) || slices.Contains(in.Roots, uuid.Nil) {
		return operation.Result{}, engine.ErrInput
	}
	const action = "registration_directory_configure"
	return p.operations.RunChecked(ctx, a.ID.String(), action, key, struct {
		ID    uuid.UUID
		Input DirectoryConfiguration
	}{id, in}, func(ctx context.Context, tx *sql.Tx) error {
		return session.LockActor(ctx, tx, a)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		// Roots are checked under the registration configuration transaction.
		// They are identifiers for immutable branches, including after archival.
		d, err := lockDirectoryState(ctx, tx, id)
		if err != nil {
			return operation.Result{}, err
		}
		r, err := lockRegistration(ctx, tx, id)
		if err != nil {
			return operation.Result{}, err
		}
		if r.state == "closed" || r.due() {
			return operation.Result{}, authenticator.ErrTerminal
		}
		if r.sessionPolicy == authenticator.AutonomousSessions {
			return operation.Result{}, authenticator.ErrSessionPolicyUnsupported
		}
		if r.version != in.Version {
			return operation.Result{}, authenticator.ErrVersion
		}
		if in.TreeVersion != "" && in.Permission != "none" {
			tree, e := ReadSharingTree(ctx, tx, uuid.Nil, id)
			if e != nil {
				return operation.Result{}, e
			}
			if tree.Revision != in.TreeVersion {
				return operation.Result{}, authenticator.ErrVersion
			}
		}
		if d.MappingMode == appdirectory.PartialMapping && in.MappingMode == appdirectory.CompleteMapping {
			if err := tx.QueryRowContext(ctx, "SELECT generation FROM recovery_state WHERE singleton=1 FOR SHARE").Scan(&d.Recovery); err != nil {
				return operation.Result{}, err
			}
			if !d.mappingReady(r.credentialVersion) {
				return operation.Result{}, authenticator.ErrConflict
			}
		}
		if in.Permission != "none" && len(in.Roots) == 0 {
			in.Roots = []uuid.UUID{r.base}
		}
		for _, root := range in.Roots {
			chain, err := organization.Hierarchy(ctx, tx, root)
			if err != nil {
				return operation.Result{}, err
			}
			if slices.ContainsFunc(chain, func(o organization.Organization) bool { return o.State != "active" }) {
				return operation.Result{}, authenticator.ErrConflict
			}
		}
		roots, err := json.Marshal(in.Roots)
		if err != nil {
			return operation.Result{}, err
		}
		epoch := uuid.New()
		if _, err := tx.ExecContext(ctx, `UPDATE app_directory SET mapping_mode=?,permission=?,local_accounts=?,root_ids=?,include_duties=?,include_display_name=?,
			scope_version=scope_version+1,epoch=?,ready=FALSE,source_ack=0,snapshot_watermark=NULL,ack_seq=0,delivered_seq=0,last_ack_at=NULL,
			mapping_ready_version=NULL,mapping_ready_credential=NULL,mapping_ready_recovery=NULL WHERE registration_id=?`,
			in.MappingMode, in.Permission, in.LocalAccounts, roots, in.Duties, in.Display, epoch[:], id[:]); err != nil {
			return operation.Result{}, err
		}
		if err := revokePersonnelSharing(ctx, tx, a.ID, r, op); err != nil {
			return operation.Result{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_directory_snapshot WHERE registration_id=?`, id[:]); err != nil {
			return operation.Result{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE app_registration SET version=version+1 WHERE id=?`, id[:]); err != nil {
			return operation.Result{}, err
		}
		if err := operation.Audit(ctx, tx, a.ID, r.base, uuid.Nil, id, op, action, in.Reason); err != nil {
			return operation.Result{}, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE audit_entry SET safe_details=JSON_SET(safe_details,'$.registration_version',?,'$.scope_version',?,
			'$.mapping_mode',?,'$.permission',?,'$.root_ids',CAST(? AS JSON),'$.include_duties',?,'$.include_display_name',?,'$.local_accounts',?)
			WHERE operation_id=? AND action=?`, strconv.FormatUint(r.version+1, 10), strconv.FormatUint(d.ScopeVersion+1, 10),
			in.MappingMode, in.Permission, roots, in.Duties, in.Display, in.LocalAccounts, op[:], action)
		return operation.Result{ID: id, State: r.state, Version: strconv.FormatUint(r.version+1, 10)}, err
	})
}

func revokePersonnelSharing(ctx context.Context, tx *sql.Tx, actor uuid.UUID, r registration, op uuid.UUID) error {
	var auth uuid.UUID
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT authorization,policy FROM stream_policy WHERE registration_id=? AND stream='personnel'", r.id[:]).Scan(&auth, &raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var before memberfeed.Policy
	if err = json.Unmarshal(raw, &before); err != nil {
		return err
	}
	if before.Expires != nil && !r.now.Before(*before.Expires) {
		return expireSharing(ctx, tx, r.id, r.base, auth, before)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM stream_policy WHERE registration_id=? AND stream='personnel'", r.id[:]); err != nil {
		return err
	}
	details := map[string]any{"before": sharingAudit(before, auth), "after": sharingAudit(memberfeed.Policy{}, uuid.Nil), "change": "revoked"}
	if err = operation.AuditDetails(ctx, tx, actor, r.base, uuid.Nil, r.id, op, "personnel_sharing_configure", details); err != nil {
		return err
	}
	return NotifyPersonnelSharing(ctx, tx, memberactivity.Log{Operation: op, Actor: actor, Org: r.base}, r.id, auth, "revoked")
}

func (c DirectoryConfig) valid() bool {
	return (!c.Display || c.Permission == "mirror") && validMappingMode(c.MappingMode) && len(c.Roots) <= 64 &&
		(c.Permission == "mirror" || c.Permission == "lookup" || (c.Permission == "none" && len(c.Roots) == 0 && !c.Display)) &&
		(!c.Duties || c.Permission == "mirror") &&
		(c.LocalAccounts == "disabled" || c.LocalAccounts == "maintenance" || (c.MappingMode == appdirectory.PartialMapping && c.LocalAccounts == "unmapped"))
}

func validMappingMode(mode string) bool {
	return mode == appdirectory.CompleteMapping || mode == appdirectory.PartialMapping
}

func (d directoryState) mappingReady(credentialVersion uint64) bool {
	return d.reviewVersion.Valid && d.reviewVersion.V == d.ScopeVersion &&
		d.reviewCredential.Valid && d.reviewCredential.V == credentialVersion && d.reviewRecovery.Valid && d.reviewRecovery.V == d.Recovery
}

func lockDirectoryState(ctx context.Context, tx *sql.Tx, id uuid.UUID) (directoryState, error) {
	out := directoryState{DirectoryStatus: DirectoryStatus{Registration: id}}
	var roots []byte
	err := tx.QueryRowContext(ctx, `SELECT mapping_mode,permission,local_accounts,root_ids,include_duties,include_display_name,scope_version,epoch,
		mapping_ready_version,mapping_ready_credential,mapping_ready_recovery,recovery_generation,ready,source_ack,ack_seq,delivered_seq,last_ack_at
		FROM app_directory WHERE registration_id=? FOR UPDATE`, id[:]).
		Scan(&out.MappingMode, &out.Permission, &out.LocalAccounts, &roots, &out.duties, &out.display, &out.ScopeVersion, &out.Epoch,
			&out.reviewVersion, &out.reviewCredential, &out.reviewRecovery,
			&out.storedRecovery, &out.Ready, &out.sourceAck, &out.Acked, &out.Delivered, &out.LastAck)
	if err != nil {
		return out, operation.DomainError(err)
	}
	err = json.Unmarshal(roots, &out.roots)
	return out, err
}

func (p *Service) AdminDirectory(ctx context.Context, a session.Actor, id uuid.UUID) (DirectoryAdminView, error) {
	var out DirectoryAdminView
	if !a.System {
		return out, authenticator.ErrForbidden
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := session.LockActor(ctx, tx, a); err != nil {
		return out, err
	}
	d, err := lockDirectoryState(ctx, tx, id)
	if err != nil {
		return out, err
	}
	r, err := readRegistration(ctx, tx, id, "")
	if err != nil {
		return out, err
	}
	if err := readDirectoryProgress(ctx, tx, r, &d); err != nil {
		return out, err
	}
	out = DirectoryAdminView{DirectoryStatus: d.DirectoryStatus, Roots: d.roots, Duties: d.duties, Display: d.display,
		MappingReady: d.mappingReady(r.credentialVersion), SourceAck: d.sourceAck}
	if r.sessionPolicy == authenticator.AutonomousSessions {
		return out, tx.Commit()
	}
	err = tx.QueryRowContext(ctx, `SELECT (SELECT snapshot_watermark FROM app_directory WHERE registration_id=?),
		GREATEST(high_seq,?)-?,COALESCE((SELECT GREATEST(0,TIMESTAMPDIFF(SECOND,committed_at,UTC_TIMESTAMP(6)))
		FROM directory_outbox WHERE seq>? ORDER BY seq LIMIT 1),0) FROM directory_clock WHERE singleton=1`,
		id[:], d.sourceAck, d.sourceAck, d.sourceAck).Scan(&out.Snapshot, &out.Pending, &out.LagSeconds)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readDirectoryProgress(ctx context.Context, tx *sql.Tx, r registration, d *directoryState) error {
	d.State = r.state
	err := tx.QueryRowContext(ctx, `SELECT r.generation,c.pruned_through,c.high_seq FROM recovery_state r JOIN directory_clock c
		ON c.singleton=r.singleton WHERE r.singleton=1`).Scan(&d.Recovery, &d.sourceFloor, &d.sourceHigh)
	d.Ready = d.Ready && d.storedRecovery == d.Recovery && d.sourceAck >= d.sourceFloor && d.sourceAck <= d.sourceHigh && r.state == "active"
	return err
}

func directoryCall[T any](ctx context.Context, p *Service, raw, action, permission string, isolation sql.IsolationLevel,
	run func(*sql.Tx, directoryState) (T, error)) (T, error) {
	var out T
	tx, err := p.db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	match, err := findCredential(ctx, tx, p.keys, raw)
	if err != nil {
		return out, err
	}
	d, err := lockDirectoryState(ctx, tx, match.Registration)
	if err != nil {
		return out, err
	}
	// Status uses the current registration, including when pause or resume
	// commits while this request is waiting for the directory lock.
	lock := ""
	if permission == "" {
		lock = " FOR SHARE"
	}
	r, err := readRegistration(ctx, tx, match.Registration, lock)
	if err != nil {
		return out, err
	}
	if !p.validCredential(r, raw) {
		return out, authenticator.ErrAppCredential
	}
	if err := readDirectoryProgress(ctx, tx, r, &d); err != nil {
		return out, err
	}
	if permission != "" && (r.state != "active" || d.Permission != permission) {
		return out, authenticator.ErrForbidden
	}
	out, runErr := run(tx, d)
	if permission != "" {
		// Take a shared registration lock at commit so snapshot generation
		// and directory delivery do not hold up safety-event delivery.
		current, err := readRegistration(ctx, tx, r.id, " FOR SHARE")
		if err != nil {
			return out, err
		}
		if !p.validCredential(current, raw) {
			return out, authenticator.ErrAppCredential
		}
		if current.state != "active" {
			return out, authenticator.ErrForbidden
		}
	}
	if runErr != nil {
		return out, runErr
	}
	var recovery uint64
	if err := tx.QueryRowContext(ctx, `SELECT generation FROM recovery_state WHERE singleton=1 FOR SHARE`).Scan(&recovery); err != nil {
		return out, err
	}
	if recovery != d.Recovery {
		return out, authenticator.ErrReconcile
	}
	if err := dbx.AuditRead(ctx, tx, uuid.Nil, uuid.Nil, uuid.Nil, r.id, action); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (p *Service) DirectoryStatus(ctx context.Context, raw string) (DirectoryStatus, error) {
	return directoryCall(ctx, p, raw, "directory_status", "", sql.LevelReadCommitted, func(_ *sql.Tx, d directoryState) (DirectoryStatus, error) {
		return d.DirectoryStatus, nil
	})
}

type MappingReview = appdirectory.MappingReview

func (p *Service) ConfirmMappingReview(ctx context.Context, raw string, in MappingReview) (MappingReview, error) {
	if in.Version == 0 || in.Prepared == nil {
		return MappingReview{}, engine.ErrInput
	}
	return directoryCall(ctx, p, raw, "mapping_review", "", sql.LevelReadCommitted, func(tx *sql.Tx, d directoryState) (MappingReview, error) {
		if d.LocalAccounts == "all" {
			return MappingReview{}, authenticator.ErrSessionPolicyUnsupported
		}
		if d.MappingMode != appdirectory.PartialMapping || in.Version != d.ScopeVersion {
			return MappingReview{}, authenticator.ErrVersion
		}
		id := d.Registration
		_, err := tx.ExecContext(ctx, `UPDATE app_directory d JOIN app_registration r ON r.id=d.registration_id
			SET d.mapping_ready_version=IF(?,d.scope_version,NULL),d.mapping_ready_credential=IF(?,r.credential_version,NULL),
			d.mapping_ready_recovery=IF(?,?,NULL) WHERE d.registration_id=?`, *in.Prepared, *in.Prepared, *in.Prepared, d.Recovery, id[:])
		return in, err
	})
}
