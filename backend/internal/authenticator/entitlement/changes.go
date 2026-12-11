package entitlement

import (
	"context"
	"database/sql"
	"slices"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
)

type access struct {
	active, crossBase, baseMember, baseDuty, bound bool
	grants                                         []uuid.UUID
}

func (a access) eligible() bool {
	return a.crossBase || a.baseMember || a.baseDuty || len(a.grants) > 0
}

type RegistrationAccess struct {
	id        uuid.UUID
	name      string
	available bool
	people    map[uuid.UUID]access
}

func Snapshot(ctx context.Context, tx *sql.Tx, registration, base uuid.UUID) (RegistrationAccess, error) {
	return snapshot(ctx, tx, registration, base, uuid.Nil, false)
}

func AvailabilitySnapshot(ctx context.Context, tx *sql.Tx, registration, base uuid.UUID) (RegistrationAccess, error) {
	return snapshot(ctx, tx, registration, base, uuid.Nil, true)
}

// Capture the same sources used at admission, including people who have never
// opened the application. Only already bound subjects receive security events.
func snapshot(ctx context.Context, tx *sql.Tx, registration, base, target uuid.UUID, includeCrossBase bool) (RegistrationAccess, error) {
	out := RegistrationAccess{id: registration, people: map[uuid.UUID]access{}}
	if err := tx.QueryRowContext(ctx, `SELECT r.name,COALESCE(`+RegistrationAvailable+`,FALSE)
		FROM app_registration r JOIN organization o ON o.id=r.base_id WHERE r.id=?`, registration[:]).Scan(&out.name, &out.available); err != nil {
		return out, err
	}
	scope := "(a.home_base_id=o.id OR s.account_id IS NOT NULL)"
	if includeCrossBase {
		scope = "(a.home_base_id=o.id OR s.account_id IS NOT NULL OR a.kind='cross_base')"
	}
	args := []any{base[:], registration[:]}
	grantScope := ""
	grantArgs := []any{registration[:]}
	if target != uuid.Nil {
		scope = "a.id=?"
		args = append(args, target[:])
		grantScope = " WHERE m.account_id=?"
		grantArgs = append(grantArgs, target[:])
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.state='active' AND NOT a.frozen,a.kind='cross_base',`+BaseMember+`,`+BaseDuty+`,s.account_id IS NOT NULL
		FROM account a JOIN organization o ON o.id=? LEFT JOIN app_subject s ON s.registration_id=? AND s.account_id=a.id WHERE `+scope, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id uuid.UUID
		var a access
		if err := rows.Scan(&id, &a.active, &a.crossBase, &a.baseMember, &a.baseDuty, &a.bound); err != nil {
			rows.Close()
			return out, err
		}
		out.people[id] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, EffectiveSources+` SELECT DISTINCT m.account_id,s.id
		FROM live s JOIN membership m ON `+GrantedUse+grantScope+` ORDER BY m.account_id,s.id`, grantArgs...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, grant uuid.UUID
		if err := rows.Scan(&id, &grant); err != nil {
			return out, err
		}
		a, ok := out.people[id]
		if ok {
			a.grants = append(a.grants, grant)
			out.people[id] = a
		}
	}
	return out, rows.Err()
}

func PublishChanges(ctx context.Context, tx *sql.Tx, before RegistrationAccess, log memberactivity.Log, registration, base uuid.UUID, immediate bool) error {
	return publishChanges(ctx, tx, before, log, registration, base, uuid.Nil, immediate)
}

func publishChanges(ctx context.Context, tx *sql.Tx, before RegistrationAccess, log memberactivity.Log, registration, base, target uuid.UUID, immediate bool) error {
	after, err := snapshot(ctx, tx, registration, base, target, false)
	if err != nil {
		return err
	}
	for id, current := range after.people {
		old := before.people[id]
		was, now := old.eligible(), current.eligible()
		if current.bound && was != now {
			if err := Publish(ctx, tx, log.Operation, registration, id, now, immediate && !now); err != nil {
				return err
			}
		}
		if old.baseMember == current.baseMember && old.baseDuty == current.baseDuty && slices.Equal(old.grants, current.grants) {
			continue
		}
		beforeAccess, afterAccess := was && old.active && before.available, now && current.active && after.available
		result := "source_changed"
		switch {
		case beforeAccess && !afterAccess:
			result = "access_revoked"
		case !beforeAccess && afterAccess:
			result = "access_granted"
		case afterAccess:
			result = "access_retained"
			removed := old.baseMember && !current.baseMember || old.baseDuty && !current.baseDuty ||
				slices.ContainsFunc(old.grants, func(id uuid.UUID) bool { return !slices.Contains(current.grants, id) })
			added := current.baseMember && !old.baseMember || current.baseDuty && !old.baseDuty ||
				slices.ContainsFunc(current.grants, func(id uuid.UUID) bool { return !slices.Contains(old.grants, id) })
			if removed && !added {
				result = "source_removed_retained"
			} else if added && !removed {
				result = "source_added_retained"
			}
		}
		if err := log.Record(ctx, tx, id, memberactivity.Change{Category: "permission", Action: "application_grant", Result: result,
			Label: after.name, Registration: after.id, Before: accessLabel(beforeAccess), After: accessLabel(afterAccess)}); err != nil {
			return err
		}
	}
	return nil
}

func RecordAvailability(ctx context.Context, tx *sql.Tx, snapshot RegistrationAccess, log memberactivity.Log, available bool, result string) error {
	change := memberactivity.Change{Category: "permission", Action: "application_availability", Result: result,
		Label: snapshot.name, Registration: snapshot.id, Before: accessLabel(!available), After: accessLabel(available)}
	for id, state := range snapshot.people {
		if state.active && state.eligible() {
			if err := log.Record(ctx, tx, id, change); err != nil {
				return err
			}
		}
	}
	return nil
}

func accessLabel(allowed bool) *string {
	if allowed {
		return memberactivity.Text("allowed")
	}
	return memberactivity.Text("unavailable")
}

func ForAccount(ctx context.Context, tx *sql.Tx, id, base uuid.UUID, apps []uuid.UUID) (map[uuid.UUID]RegistrationAccess, error) {
	result := make(map[uuid.UUID]RegistrationAccess, len(apps))
	if id == uuid.Nil {
		return result, nil
	}
	for _, app := range apps {
		before, err := snapshot(ctx, tx, app, base, id, false)
		if err != nil {
			return nil, err
		}
		result[app] = before
	}
	return result, nil
}

func PublishAccountChanges(ctx context.Context, tx *sql.Tx, before map[uuid.UUID]RegistrationAccess, log memberactivity.Log, id, base uuid.UUID, apps []uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	for _, app := range apps {
		if err := publishChanges(ctx, tx, before[app], log, app, base, id, false); err != nil {
			return err
		}
	}
	return nil
}
