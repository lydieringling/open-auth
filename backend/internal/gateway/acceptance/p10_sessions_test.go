package acceptance_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/access"
	"open-auth/internal/authenticator/application"
	"open-auth/internal/authenticator/operation"
)

const profileMigration = "025_employee_and_login.sql"
const autonomousSessionMigration = "024_autonomous_sessions.sql"

func TestP10SessionPolicyMigration(t *testing.T) {
	db := databaseAtBaseline(t, autonomousSessionMigration)
	base, id, epoch := uuid.New(), uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','P10 migration base','active')", base[:])
	sqlExec(t, db, `INSERT INTO app_registration (id,app_key,name,base_id,state,ttl_seconds)
		VALUES (?,'existing','Existing',?,'paused',86400)`, id[:], base[:])
	sqlExec(t, db, `INSERT INTO app_directory (registration_id,mapping_mode,permission,root_ids,local_accounts,epoch)
		VALUES (?,'partial','none',JSON_ARRAY(),'unmapped',?)`, id[:], epoch[:])
	applyMigration(t, db, autonomousSessionMigration)
	applyMigration(t, db, autonomousSessionMigration)
	if count(t, db, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 14 ||
		count(t, db, `SELECT COUNT(*) FROM app_registration r JOIN app_directory d ON d.registration_id=r.id
			WHERE r.id=? AND r.session_policy='managed' AND d.local_accounts='unmapped' AND d.epoch=?`, id[:], epoch[:]) != 1 {
		t.Fatal("baseline 14 failed to preserve the existing registration and directory policy")
	}
}

func TestP10AutonomousAdmission(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	const name = "p10-autonomous"
	in := map[string]any{
		"base_id": f.owner.Base, "app_key": name, "name": "P10 autonomous", "client_id": "m3-" + name, "audience": "api-" + name,
		"redirect_uri": s.origin + "/callback/" + name, "ttl_seconds": 172800, "mapping_mode": "complete",
		"session_policy": "autonomous", "reason": "Register isolated P10 application",
	}
	const registrationEndpoint = "/v1/management/registrations"
	requestJSON(t, f.admin, s.origin, "POST", registrationEndpoint, "", in, nil, 400)
	in["mapping_mode"] = "partial"
	requestJSON(t, f.user, s.origin, "POST", registrationEndpoint, "", in, nil, 403)
	var app operation.Result
	requestJSON(t, f.admin, s.origin, "POST", registrationEndpoint, "", in, &app, 200)

	var policy application.DirectoryStatus
	appCall(t, s, app.AppCredential, "GET", "/directory/status", nil, &policy, 200)
	if policy.MappingMode != "partial" || policy.Permission != "none" || policy.LocalAccounts != "all" {
		t.Fatalf("unexpected autonomous directory policy: %+v", policy)
	}
	p06Configure(t, f, f.admin, app.ID, "1", "production", "lookup", "unmapped", false, nil, 403)
	var connection application.ConnectionStatus
	appCall(t, s, app.AppCredential, "GET", "/status", nil, &connection, 200)
	if connection.SessionPolicy != "autonomous" || connection.Registration != app.ID || connection.ExpiresAt == nil {
		t.Fatalf("unexpected registration status: %+v", connection)
	}

	admit := func(token, policy, key string) *http.Response {
		fields := map[string]string{"access_token": token}
		if policy != "" {
			fields["session_policy"] = policy
		}
		proof, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return resourceRequest(t, http.DefaultClient, s.origin, "POST", "/v2/application/admissions", app.AppCredential, "", key, "application/json", proof)
	}
	firstToken := f.applicationToken(t, app, name)
	secondToken := f.applicationToken(t, app, name)
	key := uuid.NewString()
	assertBusinessError(t, admit(firstToken, "", key), 403, "SESSION_POLICY_MISMATCH")
	var first, retry access.Admission
	readJSONResponse(t, admit(firstToken, "autonomous", key), &first, 200)
	if first.Kind != "standard" || first.SessionPolicy != "autonomous" || first.Issuer != s.origin || first.Subject != f.owner.ID.String() ||
		first.RegistrationID != app.ID.String() || first.Reference == "" || first.ExpiresAt.Sub(first.ConfirmedAt) != 120*time.Second {
		t.Fatalf("unexpected autonomous admission: %+v", first)
	}
	assertBusinessError(t, admit(firstToken, "autonomous", uuid.NewString()), 409, "IDEMPOTENCY_CONFLICT")
	for _, test := range []struct {
		path string
		body string
	}{
		{"/heartbeat", `{"instance_name":"unsupported"}`},
		{"/admissions/renew", `{"admission_ref":"` + first.Reference + `"}`},
		{"/events/pull", `{"stream_epoch":"` + first.StreamEpoch + `","acked_seq":"0"}`},
		{"/events/ack", `{"stream_epoch":"` + first.StreamEpoch + `","seq":"0"}`},
		{"/events/reconcile", `{"reason":"scheduled"}`},
		{"/events/reconcile/ack", `{"snapshot_ref":"unsupported"}`},
	} {
		res := resourceRequest(t, http.DefaultClient, s.origin, "POST", "/v2/application"+test.path, app.AppCredential, "", "", "application/json", []byte(test.body))
		assertBusinessError(t, res, 403, "SESSION_POLICY_UNSUPPORTED")
	}

	f.freeze(t, true, 200)
	assertBusinessError(t, admit(secondToken, "autonomous", uuid.NewString()), 403, "ACCESS_DENIED")
	readJSONResponse(t, admit(firstToken, "autonomous", key), &retry, 200)
	if retry.Kind != first.Kind || retry.Reference != first.Reference || !retry.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatal("revocation changed an already committed autonomous decision")
	}
	f.freeze(t, false, 200)
	newToken := f.applicationToken(t, app, name)
	readJSONResponse(t, admit(newToken, "autonomous", uuid.NewString()), nil, 200)
	sqlExec(t, s.db, `UPDATE admission SET confirmed_at=TIMESTAMPADD(SECOND,-121,UTC_TIMESTAMP(6)),
		expires_at=TIMESTAMPADD(SECOND,-1,UTC_TIMESTAMP(6)) WHERE registration_id=? AND idem_key=?`, app.ID[:], key)
	assertBusinessError(t, admit(firstToken, "autonomous", key), 403, "ACCESS_DENIED")
	f.lifecycle(t, app.ID, "", "pause", "1", nil, 200)
	appCall(t, s, app.AppCredential, "GET", "/status", nil, &connection, 200)
	if connection.State != "paused" || len(connection.Instances) != 0 || connection.Reconcile || connection.OldestPendingAt != nil ||
		count(t, s.db, "SELECT COUNT(*) FROM outbox_event WHERE registration_id=?", app.ID[:]) != 0 ||
		count(t, s.db, "SELECT COUNT(*) FROM admission WHERE registration_id=?", app.ID[:]) != 2 {
		t.Fatalf("autonomous mode unexpectedly created delivery state or extra admissions: %+v", connection)
	}
	f.lifecycle(t, app.ID, "", "close", "2", nil, 200)
	assertBusinessError(t, admit(firstToken, "autonomous", key), 401, "APP_CREDENTIAL_INVALID")
}
