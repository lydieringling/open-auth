package platform

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
)

// Review recipients must meet the same current scope checks as a decision.
func hrReviewers(ctx context.Context, tx *sql.Tx, r HRRequest, grants []HRGrant) (map[uuid.UUID]time.Time, error) {
	wanted := make(map[uuid.UUID]time.Time)
	for _, g := range grants {
		if g.Account == r.Applicant || g.Account == r.In.Person || g.Role == "editor" {
			continue
		}
		err := r.In.authorizedGrant(ctx, tx, g, true)
		if err != nil && !errors.Is(err, authenticator.ErrForbidden) {
			return nil, err
		}
		if since, ok := wanted[g.Account]; err == nil && (!ok || g.From.Before(since)) {
			wanted[g.Account] = g.From
		}
	}
	return wanted, nil
}

func hrTaskAudience(ctx context.Context, tx *sql.Tx, r HRRequest, grants []HRGrant) (string, map[uuid.UUID]time.Time, error) {
	wanted, err := hrReviewers(ctx, tx, r, grants)
	if err != nil || len(wanted) > 0 {
		return "task", wanted, err
	}
	for _, g := range grants {
		if since, ok := wanted[g.Account]; g.Role == "lead" && (!ok || g.From.Before(since)) {
			wanted[g.Account] = g.From
		}
	}
	if len(wanted) == 0 {
		wanted, err = hrBaseAdmins(ctx, tx, r.In.Base)
	}
	return "vacancy", wanted, err
}

func hrBaseAdmins(ctx context.Context, tx *sql.Tx, base uuid.UUID) (map[uuid.UUID]time.Time, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.account_id,d.started_at FROM admin_duty d JOIN account a ON a.id=d.account_id JOIN organization b ON b.id=d.org_id
		WHERE d.org_id=? AND d.live_slot=1 AND b.state='active' AND a.state='active' AND NOT a.frozen
		AND a.kind='standard' AND a.home_base_id=b.id AND NOT EXISTS(SELECT 1 FROM system_admin s WHERE s.account_id=a.id)`, base[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	admins := make(map[uuid.UUID]time.Time)
	for rows.Next() {
		var id uuid.UUID
		var since time.Time
		if err = rows.Scan(&id, &since); err != nil {
			return nil, err
		}
		admins[id] = since
	}
	return admins, rows.Err()
}

func liveHRTasks(ctx context.Context, tx *sql.Tx, recipient, activity uuid.UUID) ([]uuid.UUID, error) {
	query := `SELECT r.id,t.activity_id,a.changes->>'$[0].action',a.occurred_at FROM personnel_task t
		JOIN personnel_request r ON r.id=t.request_id JOIN member_activity a ON a.id=t.activity_id
		WHERE t.recipient_id=? AND r.state='pending' AND r.expires_at>UTC_TIMESTAMP(6) AND a.retain_until>UTC_TIMESTAMP(6)`
	args := []any{recipient[:]}
	if activity != uuid.Nil {
		query += " AND t.activity_id=?"
		args = append(args, activity[:])
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	type task struct {
		request, activity uuid.UUID
		action            string
		occurred          time.Time
	}
	var tasks []task
	for rows.Next() {
		var t task
		if err := rows.Scan(&t.request, &t.activity, &t.action, &t.occurred); err != nil {
			rows.Close()
			return nil, err
		}
		tasks = append(tasks, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	grants := make(map[uuid.UUID][]HRGrant)
	for _, t := range tasks {
		r, err := readHRRequest(ctx, tx, t.request)
		if errors.Is(err, authenticator.ErrMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		now, err := dbTime(ctx, tx)
		if err != nil {
			return nil, err
		}
		if r.State != "pending" || !now.Before(r.Expires) {
			continue
		}
		err = hrTarget(ctx, tx, r.In.Base, r.In.Person, false)
		if err == nil {
			err = r.In.authorized(ctx, tx, r.Applicant, r.In.Grant, false)
		}
		if errors.Is(err, authenticator.ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		base := r.In.Base
		if _, ok := grants[base]; !ok {
			grants[base], err = hrGrants(ctx, tx, " AND g.base_id=?", base[:])
			if err != nil {
				return nil, err
			}
		}
		action, wanted, err := hrTaskAudience(ctx, tx, r, grants[base])
		if err != nil {
			return nil, err
		}
		// A renewed grant or duty must create a new task, so an earlier
		// activity can never reappear under the new authorization.
		if since, ok := wanted[recipient]; ok && !t.occurred.Before(since) && t.action == "personnel_"+action {
			ids = append(ids, t.activity)
		}
	}
	return ids, nil
}

func hrTaskFilter(ctx context.Context, tx *sql.Tx, recipient, activity uuid.UUID) (string, error) {
	ids, err := liveHRTasks(ctx, tx, recipient, activity)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(ids)
	return string(data), err
}

const hrTaskActions = "('personnel_task','personnel_vacancy')"
