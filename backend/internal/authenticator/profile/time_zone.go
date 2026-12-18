package profile

import (
	"context"
	"database/sql"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/engine"
)

type TimeZonePatch struct {
	TimeZone string `json:"time_zone"`
	Version  uint64 `json:"expected_version,string"`
}

const timeZoneAction = "profile_time_zone"

func validTimeZone(zone string) bool {
	if zone == "" || len(zone) > 64 || zone == "Local" || strings.HasPrefix(zone, "right/") || strings.HasPrefix(zone, "posix/") {
		return false
	}
	_, err := time.LoadLocation(zone)
	return err == nil
}

func recordTimeZone(ctx context.Context, tx *sql.Tx, log memberactivity.Log, id uuid.UUID, before, after string) error {
	return log.Record(ctx, tx, id, memberactivity.Change{Category: "identity", Action: timeZoneAction, Result: "changed",
		Before: &before, After: &after})
}

func (p *Service) SetTimeZone(ctx context.Context, a session.Actor, key string, in TimeZonePatch) (operation.Result, error) {
	if in.Version == 0 || !validTimeZone(in.TimeZone) {
		return operation.Result{}, engine.ErrInput
	}
	return p.operations.RunChecked(ctx, a.ID.String(), timeZoneAction, key, in,
		func(ctx context.Context, tx *sql.Tx) error { return session.LockActor(ctx, tx, a) },
		func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
			var previous string
			if err := checkVersion(ctx, tx, a.ID, in.Version, &previous); err != nil {
				return operation.Result{}, err
			}
			if err := tx.QueryRowContext(ctx, "SELECT time_zone FROM account WHERE id=?", a.ID[:]).Scan(&previous); err != nil {
				return operation.Result{}, err
			}
			if previous == in.TimeZone {
				return result(a.ID, in.Version), nil
			}
			if _, err := tx.ExecContext(ctx, "UPDATE account SET time_zone=?,version=version+1 WHERE id=?", in.TimeZone, a.ID[:]); err != nil {
				return operation.Result{}, err
			}
			if err := memberfeed.Profile(ctx, tx, a.ID, []string{"time_zone"}); err != nil {
				return operation.Result{}, err
			}
			log := memberactivity.Log{Operation: op, Actor: a.ID}
			if err := recordTimeZone(ctx, tx, log, a.ID, previous, in.TimeZone); err != nil {
				return operation.Result{}, err
			}
			return result(a.ID, in.Version+1), operation.Audit(ctx, tx, a.ID, uuid.Nil, a.ID, uuid.Nil, op, timeZoneAction)
		})
}
