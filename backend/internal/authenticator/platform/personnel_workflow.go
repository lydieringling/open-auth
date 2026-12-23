package platform

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/account"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/organization"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

type HRDecision struct {
	ID       uuid.UUID   `json:"request_id"`
	Grant    uuid.UUID   `json:"grant_id,omitzero"`
	Version  uint64      `json:"expected_version,string"`
	Decision string      `json:"decision"`
	Reason   string      `json:"reason"`
	Files    []uuid.UUID `json:"files,omitempty"`
}
type HRRequest struct {
	failure        string
	PersonLabel    string     `json:"person_label,omitempty"`
	ApplicantLabel string     `json:"applicant_label,omitempty"`
	ReviewerLabel  string     `json:"reviewer_label,omitempty"`
	Impact         *Preview   `json:"impact,omitempty"`
	In             Proposal   `json:"proposal"`
	Applicant      uuid.UUID  `json:"applicant"`
	Reviewer       uuid.UUID  `json:"reviewer,omitzero"`
	Decision       HRDecision `json:"decision,omitzero"`
	State          string     `json:"state"`
	Version        uint64     `json:"version,string"`
	Expires        time.Time  `json:"expires_at"`
}

func readHRRequest(ctx context.Context, tx *sql.Tx, id uuid.UUID) (HRRequest, error) {
	var r HRRequest
	var raw, decision []byte
	err := tx.QueryRowContext(ctx, "SELECT proposal,applicant,reviewer,state,version,expires_at,decision FROM personnel_request WHERE id=?", id[:]).Scan(&raw, &r.Applicant, &r.Reviewer, &r.State, &r.Version, &r.Expires, &decision)
	if err != nil {
		return r, operation.DomainError(err)
	}
	if len(decision) > 0 {
		if err = json.Unmarshal(decision, &r.Decision); err != nil {
			return r, err
		}
	}
	return r, json.Unmarshal(raw, &r.In)
}
func dbTime(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var now time.Time
	e := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&now)
	return now, e
}
func (p *Service) SubmitHR(ctx context.Context, a session.Actor, key string, in Proposal) (operation.Result, error) {
	var out operation.Result
	if in.ID == uuid.Nil || in.Person == uuid.Nil || in.Preview == "" || !operation.ValidReason(in.Reason) || !operation.ValidReason(in.Basis) || in.Effective.IsZero() || in.Effective.Nanosecond()%1000 != 0 {
		return out, engine.ErrInput
	}
	if !validFileSet(in.Files) {
		return out, engine.ErrInput
	}
	if err := p.verifyFiles(ctx, in.ID, in.Files); err != nil {
		return out, err
	}
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_submit", key, in, func(ctx context.Context, tx *sql.Tx) error {
		if e := lockHR(ctx, tx, a, in.Base, in.Person); e != nil {
			return e
		}
		audit := dbx.RequestAudit(ctx)
		audit.Actor, audit.ScopeOrg, audit.Subject, audit.Action = a.ID, in.Base, in.Person, "personnel_submit"
		audit.SafeDetails = map[string]any{"personnel_request_id": in.ID, "requested_grant_id": in.Grant, "requested_duty_id": in.Duty}
		return in.authorized(ctx, tx, a.ID, in.Grant, false)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		if _, e := previewHR(ctx, tx, in, false); e != nil {
			return out, e
		}
		_, v, e := personnel.Load(ctx, tx, in.Person)
		if e != nil {
			return out, e
		}
		if v != in.Version {
			return out, authenticator.ErrVersion
		}
		bindings, e := bindFiles(ctx, tx, in, a.ID, in.Files, false)
		if e != nil {
			return out, e
		}
		raw, e := json.Marshal(struct {
			Proposal
			Bindings map[string]boundFile `json:"file_bindings"`
		}{in, bindings})
		if e != nil {
			return out, e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO personnel_request(id,base_id,person_id,applicant,proposal,state,effective_at,expires_at)
 VALUES(?,?,?,?,?,'pending',?,TIMESTAMPADD(DAY,14,UTC_TIMESTAMP(6)))`, in.ID[:], in.Base[:], in.Person[:], a.ID[:], raw, in.Effective.UTC())
		if e != nil {
			return out, e
		}
		details := hrProposalAuditDetails(in)
		details["request_version"] = 1
		if e = operation.AuditDetailsScoped(ctx, tx, a.ID, hrActingOrg(in), in.Base, in.Person, uuid.Nil, op, "personnel_submit", details); e != nil {
			return out, e
		}
		if e = hrChange(ctx, tx, op, a.ID, in.Base, a.ID, in.ID, "submit", "pending"); e != nil {
			return out, e
		}
		return operation.Result{ID: in.ID, State: "pending", Version: "1"}, syncTasks(ctx, tx, in.Base)
	})
}

func (p *Service) DecideHR(ctx context.Context, a session.Actor, key string, d HRDecision) (operation.Result, error) {
	var out operation.Result
	var r HRRequest
	if d.ID == uuid.Nil || !operation.ValidReason(d.Reason) || (d.Decision != "approve" && d.Decision != "withdraw" && d.Decision != "reject") {
		return out, engine.ErrInput
	}
	var raw []byte
	if e := p.db.QueryRowContext(ctx, "SELECT proposal FROM personnel_request WHERE id=?", d.ID[:]).Scan(&raw); e != nil {
		return out, operation.DomainError(e)
	}
	var input Proposal
	if e := json.Unmarshal(raw, &input); e != nil {
		return out, e
	}
	audit := dbx.RequestAudit(ctx)
	audit.Actor, audit.ScopeOrg, audit.Subject, audit.Action = a.ID, input.Base, input.Person, "personnel_decide"
	audit.SafeDetails = map[string]any{"personnel_request_id": d.ID, "decision": d.Decision, "expected_version": d.Version,
		"requested_grant_id": d.Grant, "applicant_grant_id": input.Grant, "applicant_duty_id": input.Duty}
	if !validFileSet(input.Files, d.Files) {
		return out, engine.ErrInput
	}
	if e := p.verifyFiles(ctx, d.ID, d.Files); e != nil {
		return out, e
	}
	if d.Decision == "approve" {
		if e := p.verifyFiles(ctx, d.ID, input.Files); e != nil {
			return out, e
		}
	}
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_decide", key, d, func(ctx context.Context, tx *sql.Tx) error {
		if e := lockHR(ctx, tx, a, input.Base, input.Person); e != nil {
			return e
		}
		var e error
		r, e = readHRRequest(ctx, tx, d.ID)
		if e != nil {
			return e
		}
		audit.SafeDetails["request_version"] = r.Version
		audit.SafeDetails["required_fields"] = r.In.required()
		if d.Decision == "withdraw" {
			if r.Applicant != a.ID || len(d.Files) > 0 {
				return authenticator.ErrForbidden
			}
			return input.authorized(ctx, tx, a.ID, input.Grant, false)
		}
		if r.Applicant == a.ID {
			return authenticator.ErrForbidden
		}
		return input.authorized(ctx, tx, a.ID, d.Grant, true)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		if r.State != "pending" || d.Version != r.Version {
			return out, authenticator.ErrVersion
		}
		now, e := dbTime(ctx, tx)
		if e != nil {
			return out, e
		}
		if !now.Before(r.Expires) {
			return out, authenticator.ErrTerminal
		}
		if e = input.authorized(ctx, tx, r.Applicant, input.Grant, false); e != nil {
			return out, e
		}
		if len(d.Files) > 0 {
			grant, e := hrGrant(ctx, tx, d.Grant, a.ID, input.Base)
			if e != nil || !includes(grant.Scope.Fields, []string{"files"}) {
				return out, authenticator.ErrForbidden
			}
			if _, e = bindFiles(ctx, tx, input, a.ID, d.Files, true); e != nil {
				return out, e
			}
		}
		r.Reviewer = a.ID
		r.Decision = d
		raw, e := json.Marshal(d)
		if e != nil {
			return out, e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE personnel_request SET reviewer=?,review_grant=?,decision=?,decided_at=UTC_TIMESTAMP(6) WHERE id=?", a.ID[:], dbx.NullableID(d.Grant), raw, d.ID[:]); e != nil {
			return out, e
		}
		state := "rejected"
		var view Preview
		if d.Decision == "withdraw" {
			state = "withdrawn"
		}
		if d.Decision == "approve" {
			view, e = previewHR(ctx, tx, input, false)
			if e != nil {
				return out, e
			}
			state = "effective"
			if input.Effective.After(now) {
				state = "scheduled"
			}
		}
		return finishHR(ctx, tx, r, op, a.ID, state, view, now)
	})
}
func finishHR(ctx context.Context, tx *sql.Tx, r HRRequest, op, actor uuid.UUID, state string, view Preview, now time.Time) (operation.Result, error) {
	in := r.In
	out := operation.Result{ID: in.ID, State: state, Version: strconv.FormatUint(r.Version+1, 10)}
	details := hrProposalAuditDetails(in)
	details["applicant_id"] = r.Applicant
	details["previous_request_version"] = r.Version
	details["request_version"] = r.Version + 1
	details["previous_state"] = r.State
	details["state"] = state
	if r.failure != "" {
		details["reason_code"] = r.failure
	}
	details["review_grant_id"] = r.Decision.Grant
	if r.Decision.Decision != "" {
		details["decision"] = r.Decision.Decision
		details["decision_ref"] = in.ID
	}
	actingOrg := in.Base
	if r.State == "pending" && state == "withdrawn" {
		actingOrg = hrActingOrg(in)
	}
	result, e := tx.ExecContext(ctx, "UPDATE personnel_request SET state=?,version=version+1,file_retry_at=NULL WHERE id=? AND version=? AND state=?", state, in.ID[:], r.Version, r.State)
	if e != nil {
		return out, e
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return out, authenticator.ErrVersion
	}
	if e = clearTasks(ctx, tx, in.ID); e != nil {
		return out, e
	}
	if state == "effective" {
		if in.Cancel != uuid.Nil {
			other, e := readHRRequest(ctx, tx, in.Cancel)
			if e != nil {
				return out, e
			}
			if other.State != "scheduled" {
				return out, authenticator.ErrConflict
			}
			if _, e = finishHR(ctx, tx, other, op, actor, "cancelled", Preview{}, now); e != nil {
				return out, e
			}
		} else {
			v := view.version
			if !in.Exclude {
				if e = personnel.Save(ctx, tx, in.Base, in.Person, in.ID, op, v, view.facts, now); e != nil {
					return out, e
				}
				v++
				if _, e = tx.ExecContext(ctx, "UPDATE personnel_file SET revision=? WHERE request_id=? AND bound", v, in.ID[:]); e != nil {
					return out, e
				}
				log := memberactivity.Log{Operation: op, Actor: actor, Org: in.Base}
				if e = log.Record(ctx, tx, in.Person, memberactivity.Change{
					Reference: in.ID, Category: "personnel", Action: "personnel_effective", Result: "effective",
					Fields: in.changedKinds(), EffectiveAt: &in.Effective, AppliedAt: &now,
				}); e != nil {
					return out, e
				}
			}
			details["result_version"] = v
			details["applied_at"] = now
			if in.Candidate != uuid.Nil {
				status := "adopted"
				if in.Exclude {
					status = "excluded"
				}
				if _, e = tx.ExecContext(ctx, "UPDATE personnel_candidate SET state=?,request_id=?,reviewer=?,result_version=? WHERE id=?", status, in.ID[:], r.Reviewer[:], v, in.Candidate[:]); e != nil {
					return out, e
				}
			}
			if _, e = tx.ExecContext(ctx, "UPDATE personnel_request SET applied_at=?,result_version=? WHERE id=?", now, v, in.ID[:]); e != nil {
				return out, e
			}
			if e = memberfeed.Personnel(ctx, tx, in.Person); e != nil {
				return out, e
			}
		}
	}
	if e = operation.AuditDetailsScoped(ctx, tx, actor, actingOrg, in.Base, in.Person, uuid.Nil, op, "personnel_"+state, details); e != nil {
		return out, e
	}
	log := memberactivity.Log{Operation: op, Actor: actor, Org: in.Base, NotifyActor: state == "withdrawn"}
	change := memberactivity.Change{Reference: in.ID, Category: "personnel", Action: "personnel_result", Result: state}
	if r.State == "scheduled" || state == "scheduled" || state == "effective" {
		change.EffectiveAt = &in.Effective
	}
	if state == "effective" {
		change.AppliedAt = &now
	}
	if e = log.Record(ctx, tx, r.Applicant, change); e != nil {
		return out, e
	}
	if r.State == "pending" && actor != uuid.Nil && actor != r.Applicant && r.Decision.Decision != "" {
		review := memberactivity.Change{Reference: in.ID, Category: "personnel", Action: "personnel_review", Result: state, Decision: r.Decision.Decision}
		if e = log.Record(ctx, tx, actor, review); e != nil {
			return out, e
		}
	}
	if r.State == "scheduled" && state != "effective" {
		grants, err := hrGrants(ctx, tx, " AND g.base_id=?", in.Base[:])
		if err != nil {
			return out, err
		}
		audience, recipients, err := hrTaskAudience(ctx, tx, r, grants)
		if err != nil {
			return out, err
		}
		if audience == "vacancy" {
			change.Action = "personnel_result_vacancy"
		}
		for recipient := range recipients {
			if e = log.Record(ctx, tx, recipient, change); e != nil {
				return out, e
			}
		}
	}
	return out, e
}
func closeAppointmentRequests(ctx context.Context, tx *sql.Tx, mid uuid.UUID) error {
	ids, e := hrIDs(ctx, tx, `SELECT id FROM personnel_request WHERE state IN ('pending','scheduled') AND JSON_CONTAINS(proposal->'$.changes',JSON_OBJECT('membership_id',BIN_TO_UUID(?))) ORDER BY id`, mid[:])
	if e != nil {
		return e
	}
	for _, id := range ids {
		r, e := readHRRequest(ctx, tx, id)
		if e != nil {
			return e
		}
		now, e := dbTime(ctx, tx)
		if e != nil {
			return e
		}
		op := uuid.New()
		out, e := finishHR(ctx, tx, r, op, uuid.Nil, "invalid", Preview{}, now)
		if e != nil {
			return e
		}
		out.Operation = op
		if e = operation.RecordSystem(ctx, tx, "personnel_membership_end", out); e != nil {
			return e
		}
	}
	return nil
}

func clearTasks(ctx context.Context, tx *sql.Tx, id uuid.UUID) error {
	if _, e := tx.ExecContext(ctx, "DELETE a FROM member_activity a JOIN personnel_task t ON t.activity_id=a.id WHERE t.request_id=?", id[:]); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, "DELETE FROM personnel_task WHERE request_id=?", id[:])
	return e
}
func hrIDs(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]uuid.UUID, error) {
	rows, e := tx.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func syncTasks(ctx context.Context, tx *sql.Tx, base uuid.UUID) error {
	ids, e := hrIDs(ctx, tx, "SELECT id FROM personnel_request WHERE base_id=? AND state='pending' ORDER BY id", base[:])
	if e != nil || len(ids) == 0 {
		return e
	}
	grants, e := hrGrants(ctx, tx, " AND g.base_id=?", base[:])
	if e != nil {
		return e
	}
	for _, id := range ids {
		r, e := readHRRequest(ctx, tx, id)
		if e != nil {
			return e
		}
		now, e := dbTime(ctx, tx)
		if e != nil {
			return e
		}
		state := ""
		if !now.Before(r.Expires) {
			state = "expired"
		} else if err := r.In.authorized(ctx, tx, r.Applicant, r.In.Grant, false); errors.Is(err, authenticator.ErrForbidden) {
			state = "invalid"
		} else if err != nil {
			return err
		}
		if state != "" {
			op := uuid.New()
			out, e := finishHR(ctx, tx, r, op, uuid.Nil, state, Preview{}, now)
			if e != nil {
				return e
			}
			out.Operation = op
			if e = operation.RecordSystem(ctx, tx, "personnel_"+state, out); e != nil {
				return e
			}
			continue
		}
		action, wanted, e := hrTaskAudience(ctx, tx, r, grants)
		if e != nil {
			return e
		}
		current, e := hrIDs(ctx, tx, "SELECT recipient_id FROM personnel_task WHERE request_id=?", id[:])
		if e != nil {
			return e
		}
		for _, who := range current {
			var same bool
			if since, ok := wanted[who]; ok {
				if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM personnel_task t JOIN member_activity a ON a.id=t.activity_id
					WHERE t.request_id=? AND t.recipient_id=? AND a.changes->>'$[0].action'=?
					AND a.occurred_at>=?
					AND (a.delivered_at IS NULL OR EXISTS(SELECT 1 FROM platform_message m WHERE m.member_activity_id=a.id)))`,
					id[:], who[:], "personnel_"+action, since).Scan(&same); e != nil {
					return e
				}
			}
			if same {
				delete(wanted, who)
				continue
			}
			if _, e = tx.ExecContext(ctx, `DELETE a,t FROM personnel_task t LEFT JOIN member_activity a ON a.id=t.activity_id WHERE t.request_id=? AND t.recipient_id=?`, id[:], who[:]); e != nil {
				return e
			}
		}
		for who := range wanted {
			op := uuid.New()
			if e = hrChange(ctx, tx, op, uuid.Nil, base, who, id, action, "pending"); e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, `INSERT INTO personnel_task SELECT ?,recipient_id,id FROM member_activity WHERE operation_id=? AND recipient_id=?`, id[:], op[:], who[:]); e != nil {
				return e
			}
		}
	}
	return nil
}

func (p *Service) ProcessPersonnel(ctx context.Context) (bool, error) {
	var id, base, person uuid.UUID
	var raw, decision []byte
	err := p.db.QueryRowContext(ctx, `SELECT id,base_id,person_id,proposal,decision FROM personnel_request q
 WHERE q.state='scheduled' AND q.effective_at<=UTC_TIMESTAMP(6)
 AND (q.file_retry_at IS NULL OR q.file_retry_at<=UTC_TIMESTAMP(6))
 AND NOT EXISTS(SELECT 1 FROM personnel_request earlier WHERE earlier.person_id=q.person_id AND earlier.state='scheduled'
 AND (earlier.effective_at,earlier.id)<(q.effective_at,q.id))
 ORDER BY q.effective_at,q.id LIMIT 1`).Scan(&id, &base, &person, &raw, &decision)
	if err == sql.ErrNoRows {
		return p.tickPersonnel(ctx)
	}
	if err != nil {
		return false, err
	}
	var in Proposal
	var d HRDecision
	if err = json.Unmarshal(raw, &in); err != nil {
		return false, err
	}
	if err = json.Unmarshal(decision, &d); err != nil {
		return false, err
	}
	invalidFiles := !validFileSet(in.Files, d.Files)
	if !invalidFiles {
		err = p.verifyFiles(ctx, id, append(in.Files, d.Files...))
	}
	if err != nil {
		// Keep the gap visible for this person, but allow unrelated requests
		// and natural boundaries to progress even if the blob store is down.
		retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, markErr := p.db.ExecContext(retry, "UPDATE personnel_request SET file_retry_at=UTC_TIMESTAMP(6)+INTERVAL 30 SECOND WHERE id=? AND state='scheduled'", id[:])
		return false, errors.Join(err, markErr)
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, _, err = organization.Lock(ctx, tx, base, false); err != nil {
		return false, err
	}
	r, err := readHRRequest(ctx, tx, id)
	if err != nil || r.State != "scheduled" {
		return false, err
	}
	if err = account.LockAll(ctx, tx, person, r.Applicant, r.Reviewer); err != nil {
		return false, err
	}
	now, err := dbTime(ctx, tx)
	if err != nil {
		return false, err
	}
	state := "effective"
	var view Preview
	if invalidFiles {
		r.failure = "file_set_invalid"
		err = authenticator.ErrConflict
	} else if err = hrTarget(ctx, tx, base, person, false); err == nil {
		err = in.authorized(ctx, tx, r.Applicant, in.Grant, false)
	}
	if err == nil {
		err = in.authorized(ctx, tx, r.Reviewer, d.Grant, true)
	}
	if err == nil {
		view, err = previewHR(ctx, tx, in, false)
	}
	if err != nil {
		if !errors.Is(err, authenticator.ErrForbidden) && !errors.Is(err, authenticator.ErrConflict) && !errors.Is(err, authenticator.ErrVersion) {
			return false, err
		}
		state = "conflict"
	}
	op := uuid.New()
	out, err := finishHR(ctx, tx, r, op, uuid.Nil, state, view, now)
	if err != nil {
		return false, err
	}
	out.Operation = op
	if err = operation.RecordSystem(ctx, tx, "personnel_execute", out); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (p *Service) tickPersonnel(ctx context.Context) (bool, error) {
	tx, e := dbx.Begin(ctx, p.db)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	bases, e := hrIDs(ctx, tx, `SELECT base_id FROM personnel_request WHERE state='pending' UNION SELECT base_id FROM personnel_root WHERE next_boundary<=UTC_TIMESTAMP(6) UNION SELECT base_id FROM personnel_grant WHERE state='active' AND valid_until<=UTC_TIMESTAMP(6) ORDER BY base_id`)
	if e != nil {
		return false, e
	}
	for _, base := range bases {
		if _, _, e = organization.Lock(ctx, tx, base, false); e != nil {
			return false, e
		}
		expired, e := hrIDs(ctx, tx, "SELECT id FROM personnel_grant WHERE base_id=? AND state='active' AND valid_until<=UTC_TIMESTAMP(6)", base[:])
		if e != nil {
			return false, e
		}
		for _, id := range expired {
			prior, e := readHRGrantRecord(ctx, tx, id)
			if e != nil {
				return false, e
			}
			if prior.State != "active" {
				continue
			}
			op := uuid.New()
			event := hrGrantEvent{operation: op, authorityKind: "platform", action: "personnel_grant_expire",
				reason: "grant_expired", reasonCode: "grant_expired", at: *prior.Until}
			if e = changeAutomaticHRGrant(ctx, tx, prior, "expired", event); e != nil {
				return false, e
			}
			if prior.Role == "lead" {
				event.authority, event.authorityKind = id, "grant"
				event.action, event.reason, event.reasonCode = "personnel_grant_pause", "authority_expired", "authority_expired"
				if e = removeAuthority(ctx, tx, id, base, event); e != nil {
					return false, e
				}
			}
			out := operation.Result{ID: id, Operation: op, State: "expired", Version: strconv.FormatUint(prior.Version+1, 10)}
			if e = operation.RecordSystem(ctx, tx, "personnel_grant_expire", out); e != nil {
				return false, e
			}
		}
		if e = syncTasks(ctx, tx, base); e != nil {
			return false, e
		}
		people, e := hrIDs(ctx, tx, "SELECT person_id FROM personnel_root WHERE base_id=? AND next_boundary<=UTC_TIMESTAMP(6) ORDER BY person_id LIMIT 100", base[:])
		if e != nil {
			return false, e
		}
		for _, id := range people {
			t, _, e := personnel.Load(ctx, tx, id)
			if e != nil {
				return false, e
			}
			now, e := dbTime(ctx, tx)
			if e != nil {
				return false, e
			}
			if _, e = tx.ExecContext(ctx, "UPDATE personnel_root SET next_boundary=? WHERE person_id=?", t.Next(now), id[:]); e != nil {
				return false, e
			}
			if e = memberfeed.Personnel(ctx, tx, id); e != nil {
				return false, e
			}
		}
	}
	return false, tx.Commit()
}
