package acceptance_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/jpeg"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/profile"
)

const subjectAvatarMigration = "023_subject_avatar.sql"

func TestSubjectAvatarMigration(t *testing.T) {
	db := databaseAtBaseline(t, subjectAvatarMigration)
	base, id := uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','Migration base','active')", base[:])
	sqlExec(t, db, `INSERT INTO app_registration (id,app_key,name,base_id,state,ttl_seconds,sync_display_name,sync_time_zone)
		VALUES (?,'existing','Existing',?,'paused',86400,TRUE,TRUE)`, id[:], base[:])
	applyMigration(t, db, subjectAvatarMigration)
	if count(t, db, "SELECT baseline_version FROM schema_baseline WHERE singleton=1") != 13 ||
		count(t, db, "SELECT COUNT(*) FROM app_registration WHERE sync_display_name AND sync_time_zone AND NOT sync_avatar") != 1 {
		t.Fatal("upgrade changed existing grants or enabled avatar access")
	}
	sqlExec(t, db, "UPDATE app_registration SET sync_avatar=TRUE WHERE id=?", id[:])
	applyMigration(t, db, subjectAvatarMigration)
	if count(t, db, "SELECT COUNT(*) FROM app_registration WHERE sync_avatar") != 1 {
		t.Fatal("reapplying the migration lost a grant")
	}
}

func TestSubjectDisplayFields(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	avatars := profile.NewAvatars(avatarMongo(t, s.db))
	s.avatars = avatars
	s.rebuild(t)
	app := f.register(t, "display")
	admitted := f.admit(t, app, "display")
	path := "/subjects/" + admitted.Subject
	other := f.register(t, "unrelated")
	f.lifecycle(t, other.ID, "", "configure", "1", map[string]any{"sync_avatar": true}, 200)
	appCall(t, s, other.AppCredential, "GET", path, nil, nil, 404)

	// Check the exact projection so nulls, private identifiers and full images cannot slip through.
	clientEnabled := true
	check := func(eligible bool, name, zone string, avatar bool) {
		t.Helper()
		var out map[string]any
		appCall(t, s, app.AppCredential, "GET", path, nil, &out, 200)
		if out["sub"] != admitted.Subject || out["eligibility"] != eligible || out["instant_cutoff"] == nil {
			t.Fatal("unexpected subject status")
		}
		want := 3
		if eligible && clientEnabled {
			want++
			if out["account_kind"] != "standard" {
				t.Fatal("missing standard account type")
			}
		}
		for field, expected := range map[string]string{"display_name": name, "time_zone": zone} {
			if expected != "" {
				want++
				if out[field] != expected {
					t.Fatalf("incorrect %s", field)
				}
			}
		}
		if avatar {
			want++
			data, _ := out["avatar_thumbnail"].(string)
			raw, err := base64.StdEncoding.DecodeString(data)
			if err != nil || len(raw) > 3072 {
				t.Fatal("invalid or oversized thumbnail")
			}
			if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if len(out) != want {
			t.Fatalf("got %d fields, expected %d", len(out), want)
		}
	}
	const resource = "/v1/profile/avatar"
	version := func() string { return fmt.Sprintf(`"%d"`, p06Me(t, s, f.user).Version) }
	assertStatus(t, resourceRequest(t, f.user, s.origin, "PUT", resource, "", version(), uuid.NewString(), "image/png", samplePNG(t, 32)), 200)
	check(true, "", "", false)
	f.lifecycle(t, app.ID, "", "configure", "1", map[string]any{"sync_avatar": true}, 200)
	check(true, "", "", true)
	f.lifecycle(t, app.ID, "", "configure", "2", map[string]any{"sync_display_name": true, "sync_time_zone": true}, 200)
	me := p06Me(t, s, f.user)
	check(true, me.Display, me.TimeZone, true)
	var snapshot struct{ Items []map[string]any }
	appCall(t, s, app.AppCredential, "POST", "/events/reconcile", map[string]string{"reason": "scheduled"}, &snapshot, 200)
	if len(snapshot.Items) != 1 || len(snapshot.Items[0]) != 4 || snapshot.Items[0]["display_name"] != me.Display {
		t.Fatal("single-subject preferences entered reconciliation")
	}
	s.avatars = nil
	s.rebuild(t)
	check(true, me.Display, me.TimeZone, false)
	s.avatars = avatars
	s.rebuild(t)
	clientEnabled = false
	sqlExec(t, s.db, "UPDATE oidc_client SET enabled=FALSE WHERE registration_id=?", app.ID[:])
	check(true, "", "", false)
	clientEnabled = true
	sqlExec(t, s.db, "UPDATE oidc_client SET enabled=TRUE WHERE registration_id=?", app.ID[:])
	f.freeze(t, true, 200)
	check(false, "", "", false)
	f.freeze(t, false, 200)
	check(true, me.Display, me.TimeZone, true)
	f.lifecycle(t, app.ID, "", "pause", "3", nil, 200)
	check(false, "", "", false)
	f.lifecycle(t, app.ID, "", "resume", "4", nil, 200)
	f.lifecycle(t, app.ID, "", "configure", "5", map[string]any{"sync_avatar": false}, 200)
	check(true, me.Display, me.TimeZone, false)
	f.lifecycle(t, app.ID, "", "configure", "6", map[string]any{"sync_avatar": true, "sync_display_name": false}, 200)
	check(true, "", me.TimeZone, true)
	assertStatus(t, resourceRequest(t, f.user, s.origin, "DELETE", resource, "", version(), uuid.NewString(), "", nil), 200)
	check(true, "", me.TimeZone, false)
}
