package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/appdirectory"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/directorypilot"
)

func TestP07DirectoryActivityCommit(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	org := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P07 mirror rebuild fixture")
	membership := p06Member(t, f, org, f.owner.ID)

	var beforeCommit atomic.Pointer[func(context.Context) error]
	var statusCalls atomic.Int32
	client := &http.Client{Timeout: 5 * time.Second, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if change := beforeCommit.Load(); change != nil && req.URL.Path == "/v2/application/directory/status" && statusCalls.Add(1) == 2 {
			if err := (*change)(req.Context()); err != nil {
				return nil, err
			}
		}
		return http.DefaultTransport.RoundTrip(req)
	})}
	pilot := p06Pilot(t, f, "p07-review-rebuild", directorypilot.Administrative, "mirror", "maintenance", nil, false, client)
	if err := pilot.node.SyncDirectory(t.Context()); err != nil {
		t.Fatal(err)
	}
	browser := p06PilotLogin(t, s, pilot, f.login, f.password)

	for _, change := range []struct {
		name            string
		changesEpoch    bool
		changesRecovery bool
		apply           func(context.Context, appdirectory.DirectoryStatus) error
	}{
		{"snapshot rebuild", true, false, func(ctx context.Context, status appdirectory.DirectoryStatus) error {
			body, err := json.Marshal(appdirectory.DirectoryEpoch{Epoch: status.Epoch})
			if err != nil {
				return err
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.origin+"/v2/application/directory/snapshots", bytes.NewReader(body))
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+pilot.app.AppCredential)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("directory rebuild returned %s", resp.Status)
			}
			return nil
		}},
		{"platform recovery", false, true, func(ctx context.Context, _ appdirectory.DirectoryStatus) error {
			_, err := s.db.ExecContext(ctx, "UPDATE recovery_state SET generation=generation+1,applied_at=UTC_TIMESTAMP(6) WHERE singleton=1")
			return err
		}},
		{"snapshot no longer ready", false, false, func(ctx context.Context, status appdirectory.DirectoryStatus) error {
			_, err := s.db.ExecContext(ctx, "UPDATE app_directory SET ready=FALSE WHERE registration_id=?", status.Registration[:])
			return err
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			initial := pilot.status(t, s)
			if !initial.Ready {
				t.Fatal("the initial mirror was not ready")
			}
			mutate := func(ctx context.Context) error { return change.apply(ctx, initial) }
			statusCalls.Store(0)
			beforeCommit.Store(&mutate)
			defer beforeCommit.Store(nil)

			record := map[string]string{"organization_id": org.String(), "detail": change.name}
			requestJSON(t, browser, pilot.origin, "POST", "/activities", "", record, nil, http.StatusConflict)
			beforeCommit.Store(nil)
			after := pilot.status(t, s)
			if after.Ready || after.ScopeVersion != initial.ScopeVersion ||
				(after.Epoch != initial.Epoch) != change.changesEpoch || (after.Recovery != initial.Recovery) != change.changesRecovery {
				t.Fatalf("unexpected directory status after %s: %+v", change.name, after)
			}
			if count(t, pilot.db, "SELECT COUNT(*) FROM pilot_activity WHERE detail=?", change.name) != 0 {
				t.Fatal("the business write survived a directory generation change")
			}
			if err := pilot.node.SyncDirectory(t.Context()); err != nil {
				t.Fatal(err)
			}
			requestJSON(t, browser, pilot.origin, "POST", "/activities", "", record, nil, http.StatusCreated)
			if count(t, pilot.db, "SELECT COUNT(*) FROM pilot_activity WHERE detail=? AND directory_relation_id=?", change.name, membership.String()) != 1 {
				t.Fatal("retry did not persist a record with the recovered directory relationship")
			}
		})
	}
}

func TestP07LocalAndMirrorActivities(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	mirrored := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P07 mapped department")
	membership := p06Member(t, f, mirrored, f.owner.ID)
	roots := []uuid.UUID{mirrored}
	pilot := p06Pilot(t, f, "p07-activity-owners", directorypilot.Production, "lookup", "maintenance", roots, false, nil)
	ops := pilot.maintainer(t)
	var person, local, unrelated struct{ ID string }
	requestJSON(t, ops, pilot.origin, "POST", "/personnel", "", map[string]any{
		"display_name": "P07 mapped staff", "identity": appdirectory.Identity{Issuer: s.origin, Subject: f.owner.ID.String()},
	}, &person, 201)
	requestJSON(t, ops, pilot.origin, "POST", "/organizations", "", map[string]string{"name": "P07 local site"}, &local, 201)
	requestJSON(t, ops, pilot.origin, "POST", "/organizations", "", map[string]string{"name": "P07 unrelated site"}, &unrelated, 201)
	requestJSON(t, ops, pilot.origin, "POST", "/relations", "", map[string]string{
		"organization_id": local.ID, "person_id": person.ID, "position": "P07 local operator",
	}, nil, 201)
	browser := p06PilotLogin(t, s, pilot, f.login, f.password)
	write := func(org string, status int) {
		t.Helper()
		requestJSON(t, browser, pilot.origin, "POST", "/activities", "", map[string]string{"organization_id": org, "detail": "P07 activity"}, nil, status)
	}
	write(local.ID, 201)
	p06Configure(t, f, f.admin, pilot.app.ID, "2", directorypilot.Production, "mirror", "maintenance", false, roots, 200)
	write(local.ID, 201)
	write(mirrored.String(), 409)
	if err := pilot.node.SyncDirectory(t.Context()); err != nil {
		t.Fatal(err)
	}
	write(local.ID, 201)
	write(mirrored.String(), 201)
	write(unrelated.ID, 403)
	write(f.owner.Base.String(), 409)
	if count(t, pilot.db, "SELECT COUNT(*) FROM pilot_activity WHERE person_id=? AND organization_id=? AND directory_relation_id IS NULL", person.ID, local.ID) != 3 ||
		count(t, pilot.db, "SELECT COUNT(*) FROM pilot_activity WHERE person_id=? AND organization_id=? AND directory_relation_id=?", person.ID, mirrored.String(), membership.String()) != 1 ||
		count(t, pilot.db, "SELECT COUNT(*) FROM pilot_activity") != 4 {
		t.Fatal("the business database did not preserve the separate local and mirrored relationship evidence")
	}
}

func TestP07BusinessDateBoundaries(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	org := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P07 business date fixture")
	person := consolePerson(t, f, f.owner.Base, "P07 dated member")
	historyPath := "/v1/management/accounts/" + person.id.String() + "/membership-history?"
	rosterPath := "/v1/management/organizations/" + org.String() + "/roster-check"
	for _, day := range []struct{ date, zone, start string }{
		{"2026-03-08", "America/Havana", "2026-03-08T05:00:00Z"},
		{"2026-11-01", "America/Havana", "2026-11-01T04:00:00Z"},
		{"2026-03-08", "Etc/GMT-8", "2026-03-07T16:00:00Z"},
		{"2011-12-30", "Pacific/Apia", ""},
	} {
		t.Run(day.date+" "+day.zone, func(t *testing.T) {
			path := historyPath + url.Values{"on": {day.date}, "time_zone": {day.zone}, "acting_org_id": {org.String()}}.Encode()
			check := map[string]any{"as_of": day.date, "time_zone": day.zone, "source": "P07 generated roster", "people": []platform.RosterCandidate{
				{SourceID: "dated-member", Name: "P07 dated member", Org: org, Account: person.id},
			}}
			if day.start == "" {
				requestJSON(t, f.admin, s.origin, "GET", path, "", nil, nil, 400)
				requestJSON(t, f.admin, s.origin, "POST", rosterPath, "", check, nil, 400)
				return
			}
			start, err := time.Parse(time.RFC3339, day.start)
			if err != nil {
				t.Fatal(err)
			}
			var relation operation.Result
			requestJSON(t, f.admin, s.origin, "POST", "/v1/management/memberships/history", "", map[string]any{
				"acting_org_id": org, "account_id": person.id, "valid_from": start, "valid_until": start.Add(time.Microsecond),
				"reason": "Fixture effective at the first instant of the business day",
			}, &relation, 200)
			var history []platform.RosterRelationship
			requestJSON(t, f.admin, s.origin, "GET", path, "", nil, &history, 200)
			if len(history) != 1 || history[0].ID != relation.ID {
				t.Fatalf("history did not use the first instant of the business day: %+v", history)
			}
			var roster platform.RosterCheck
			requestJSON(t, f.admin, s.origin, "POST", rosterPath, "", check, &roster, 200)
			if roster.Rows != 1 || len(roster.Issues) != 0 {
				t.Fatalf("roster check did not use the first instant of the business day: %+v", roster)
			}
		})
	}
}
