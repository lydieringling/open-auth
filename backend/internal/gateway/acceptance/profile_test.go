package acceptance_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/oauth2"
	"open-auth/internal/authenticator/application"

	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
	"open-auth/internal/dbx"
)

func samplePNG(t *testing.T, width int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, 10))
	img.Set(1, 1, color.RGBA{R: 50, B: 180, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func resourceRequest(t *testing.T, client *http.Client, origin, method, path, bearer, tag, idem, media string, body []byte) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, origin+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if client.Jar != nil {
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", browserCookie(client, origin, "open_auth_csrf"))
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	if media != "" {
		req.Header.Set("Content-Type", media)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestM3BrandingAndAuditScope(t *testing.T) {
	f := newM3Fixture(t)
	a, b := f.register(t, "brand-a"), f.register(t, "brand-b")
	const branding = "/v2/application/branding"
	req := func(method, path, raw, tag, key, mime string, data []byte) *http.Response {
		return resourceRequest(t, http.DefaultClient, f.s.origin, method, path, raw, tag, key, mime, data)
	}
	var displayed operation.Branding
	res := req("GET", branding, b.AppCredential, "", "", "", nil)
	readJSONResponse(t, res, &displayed, 200)
	if displayed.HasLogo || res.Header.Get("ETag") != `"0"` {
		t.Fatal("unexpected initial branding version")
	}
	key := uuid.NewString()
	pngBytes := samplePNG(t, 20)
	res = req("PUT", branding+"/logo", a.AppCredential, "", key, "image/png", pngBytes)
	assertStatus(t, res, 428)
	assertStatus(t, req("PUT", branding+"/logo", a.AppCredential, `"0"`, key, "image/png", []byte("not image data")), 415)
	assertStatus(t, req("PUT", branding+"/logo", a.AppCredential, `"0"`, key, "image/png", make([]byte, 256*1024+1)), 413)
	assertStatus(t, req("PUT", branding+"/logo", a.AppCredential, `"0"`, key, "image/png", samplePNG(t, 1025)), 400)
	res = req("PUT", branding+"/logo", a.AppCredential, `"0"`, key, "image/png", pngBytes)
	readJSONResponse(t, res, &displayed, 200)
	if !displayed.HasLogo || displayed.Version != 1 {
		t.Fatal("logo version not committed")
	}
	res = req("PUT", branding+"/logo", a.AppCredential, `"0"`, key, "image/png", pngBytes)
	readJSONResponse(t, res, &displayed, 200)
	if res.Header.Get("ETag") != `"1"` {
		t.Fatal("idempotent branding replay changed ETag")
	}
	assertStatus(t, req("DELETE", branding+"/logo", a.AppCredential, `"0"`, uuid.NewString(), "", nil), 412)
	appCall(t, f.s, b.AppCredential, "GET", "/branding", nil, &displayed, 200)
	if displayed.HasLogo {
		t.Fatal("application received another registration's logo")
	}

	login := newBrowser(t)
	client := f.oauth(t, "brand-a", a.OIDCSecret)
	getAuth := func(c oauth2.Config, status int) {
		t.Helper()
		res, err := login.Get(c.AuthCodeURL(testSecret(16), oidc.Nonce(testSecret(16)), oauth2.S256ChallengeOption(oauth2.GenerateVerifier())))
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, res, status)
	}
	wrong := client
	wrong.RedirectURL = f.s.origin + "/wrong"
	getAuth(wrong, 400)
	res, err := login.Get(f.s.origin + "/oidc/interaction/logo")
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 404)
	getAuth(client, 200)
	res, err = login.Get(f.s.origin + "/oidc/interaction/logo")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 200)
	if res.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, pngBytes) {
		t.Fatal("missing validated client logo")
	}
	getAuth(f.oauth(t, "brand-b", b.OIDCSecret), 200)
	res, err = login.Get(f.s.origin + "/oidc/interaction/logo")
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, res, 404)
	res = resourceRequest(t, f.user, f.s.origin, "GET", "/v1/management/registrations/"+a.ID.String()+"/logo?acting_org_id="+f.owner.Base.String(), "", "", "", "", nil)
	assertStatus(t, res, 200)
	res = resourceRequest(t, f.user, f.s.origin, "GET", "/v1/management/registrations/"+a.ID.String()+"/logo?acting_org_id="+uuid.NewString(), "", "", "", "", nil)
	assertStatus(t, res, 403)
	sqlExec(t, f.s.db, "UPDATE app_registration SET credential_expires_at=TIMESTAMPADD(SECOND,-1,UTC_TIMESTAMP(6)) WHERE id=?", a.ID[:])
	assertStatus(t, req("DELETE", branding+"/logo", a.AppCredential, `"1"`, uuid.NewString(), "", nil), 401)

	var audit platform.AuditPage
	path := "/v1/management/audit"
	requestJSON(t, f.admin, f.s.origin, "GET", path+"?limit=2", "", nil, &audit, 200)
	if len(audit.Data) != 2 || audit.Next == "" {
		t.Fatal("missing audit pagination")
	}
	requestJSON(t, f.user, f.s.origin, "GET", path+"?acting_org_id="+f.owner.Base.String()+"&cursor="+url.QueryEscape(audit.Next), "", nil, nil, 400)
	requestJSON(t, f.user, f.s.origin, "GET", path+"?acting_org_id="+uuid.NewString(), "", nil, nil, 403)
	requestJSON(t, f.user, f.s.origin, "GET", path+"?acting_org_id="+f.owner.Base.String(), "", nil, &audit, 200)
	if len(audit.Data) == 0 {
		t.Fatal("no in-scope audit records")
	}
	for _, row := range audit.Data {
		if row.Org == nil || *row.Org != f.owner.Base || row.Action == "branding_write" {
			t.Fatal("organization audit escaped its business scope")
		}
	}
	csv := resourceRequest(t, f.user, f.s.origin, "GET", path+"/export?acting_org_id="+f.owner.Base.String(), "", "", "", "", nil)
	data, err := io.ReadAll(csv.Body)
	if err != nil {
		t.Fatal(err)
	}
	assertStatus(t, csv, 200)
	if !strings.HasPrefix(csv.Header.Get("Content-Type"), "text/csv") || bytes.Contains(data, []byte(a.AppCredential)) ||
		bytes.Contains(data, []byte(a.OIDCSecret)) || bytes.Contains(data, []byte("branding_write")) {
		t.Fatal("audit export exceeded organization scope or disclosed sensitive data")
	}
}

func avatarDataset(t *testing.T, sqlDB *sql.DB) bson.Binary {
	t.Helper()
	var id uuid.UUID
	if err := sqlDB.QueryRow("SELECT dataset_id FROM avatar_storage_owner WHERE singleton=1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return bson.Binary{Subtype: 4, Data: id[:]}
}

func avatarMongo(t *testing.T, sqlDB *sql.DB) *mongo.Database {
	t.Helper()
	raw := os.Getenv("OPEN_AUTH_MONGO_URI")
	if raw == "" {
		t.Skip("set OPEN_AUTH_MONGO_URI for the isolated avatar test")
	}
	uri, err := url.Parse(raw)
	if err != nil || uri.Scheme != "mongodb" || (uri.Hostname() != "localhost" && !net.ParseIP(uri.Hostname()).IsLoopback()) || strings.Contains(uri.Host, ",") {
		t.Fatal("avatar test requires loopback MongoDB")
	}
	c, err := mongo.Connect(options.Client().ApplyURI(raw))
	if err != nil {
		t.Fatal("could not configure isolated MongoDB client")
	}
	t.Cleanup(func() { _ = c.Disconnect(context.Background()) })
	db := c.Database("open_auth_it_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	infos, err := c.Database("open_auth").ListCollectionSpecifications(ctx, bson.D{{Key: "name", Value: "avatar_blob"}})
	if err != nil || len(infos) != 1 {
		t.Fatal("Compose avatar collection unavailable")
	}
	var validator struct {
		Rules []bson.Raw `bson:"$and"`
	}
	if err := infos[0].Options.Lookup("validator").Unmarshal(&validator); err != nil {
		t.Fatal(err)
	}
	var imageSchema, properties bson.M
	rawSchema := validator.Rules[0].Lookup("$jsonSchema").Document()
	if err := bson.Unmarshal(rawSchema, &imageSchema); err != nil {
		t.Fatal(err)
	}
	if err := rawSchema.Lookup("properties").Unmarshal(&properties); err != nil {
		t.Fatal(err)
	}
	properties["dataset_id"] = bson.M{"bsonType": "binData"}
	properties["thumbnail_jpeg"] = bson.M{"bsonType": "binData"}
	imageSchema["properties"] = properties
	pairedValidator := bson.M{"$and": bson.A{bson.M{"$jsonSchema": imageSchema}, validator.Rules[1]}}
	if err := db.CreateCollection(ctx, "personnel_blob"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCollection(ctx, "avatar_blob", options.CreateCollection().SetValidator(pairedValidator)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.Drop(ctx); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.Collection("avatar_storage_owner").InsertOne(ctx, bson.M{"_id": "mysql", "dataset_id": avatarDataset(t, sqlDB)}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestP02AvatarCleanupRequiresPairedStorage(t *testing.T) {
	ctx := t.Context()
	type avatarFixture struct {
		sql    *sql.DB
		mongo  *mongo.Database
		live   uuid.UUID
		orphan uuid.UUID
		recent uuid.UUID
		legacy uuid.UUID
	}
	prepare := func() avatarFixture {
		sqlDB := testDatabase(t)
		f := avatarFixture{sqlDB, avatarMongo(t, sqlDB), uuid.New(), uuid.New(), uuid.New(), uuid.New()}
		account := uuid.New()
		sqlExec(t, sqlDB, `INSERT INTO account (id,login_name,display_name,state,created_at)
			VALUES (?,'avatar-fixture','Synthetic avatar account','active',UTC_TIMESTAMP(6))`, account[:])
		sqlExec(t, sqlDB, "INSERT INTO avatar (account_id,blob_id,version,updated_at) VALUES (?,?,1,UTC_TIMESTAMP(6))", account[:], f.live[:])
		for _, id := range []uuid.UUID{f.live, f.orphan, f.recent, f.legacy} {
			blob := bson.M{"_id": bson.Binary{Subtype: 4, Data: id[:]}, "account_id": bson.Binary{Subtype: 4, Data: account[:]},
				"media_type": "image/png", "image_bytes": samplePNG(t, 10), "width": 10, "height": 10,
				"created_at": time.Now().UTC().Add(-48 * time.Hour)}
			if id != f.legacy {
				blob["dataset_id"] = avatarDataset(t, sqlDB)
			}
			if id == f.recent {
				blob["created_at"] = time.Now().UTC()
			}
			if _, err := f.mongo.Collection("avatar_blob").InsertOne(ctx, blob); err != nil {
				t.Fatal(err)
			}
		}
		return f
	}
	a, b := prepare(), prepare()
	check := func(f avatarFixture, id uuid.UUID, want int64) {
		t.Helper()
		n, err := f.mongo.Collection("avatar_blob").CountDocuments(ctx, bson.M{"_id": bson.Binary{Subtype: 4, Data: id[:]}})
		if err != nil || n != want {
			t.Fatalf("avatar %s in isolated database %s: found %d, want %d (%v)", id, f.mongo.Name(), n, want, err)
		}
	}
	if err := profile.NewAvatars(a.mongo).Reap(ctx, b.sql); err == nil {
		t.Fatal("cleanup accepted a foreign MySQL dataset")
	}
	store := profile.NewAvatars(a.mongo)
	if _, err := store.BackfillThumbnails(ctx, b.sql); err == nil {
		t.Fatal("thumbnail migration accepted a foreign MySQL dataset")
	}
	for _, want := range []int64{1, 0} {
		if n, err := store.BackfillThumbnails(ctx, a.sql); err != nil || n != want {
			t.Fatalf("thumbnail migration updated %d objects, expected %d: %v", n, want, err)
		}
	}
	if n, err := a.mongo.Collection("avatar_blob").CountDocuments(ctx, bson.M{
		"_id": bson.Binary{Subtype: 4, Data: a.live[:]}, "thumbnail_jpeg": bson.M{"$exists": true},
	}); err != nil || n != 1 {
		t.Fatalf("expected only the live object to receive a thumbnail: %d, %v", n, err)
	}
	if err := profile.NewAvatars(b.mongo).Reap(ctx, a.sql); err == nil {
		t.Fatal("cleanup accepted a foreign MongoDB dataset")
	}
	owner := bson.M{"_id": "mysql"}
	if _, err := a.mongo.Collection("avatar_storage_owner").DeleteOne(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := profile.NewAvatars(a.mongo).Reap(ctx, a.sql); err == nil {
		t.Fatal("cleanup accepted an unpaired MongoDB dataset")
	}
	for _, f := range []avatarFixture{a, b} {
		for _, id := range []uuid.UUID{f.live, f.orphan, f.recent, f.legacy} {
			check(f, id, 1)
		}
	}
	owner["dataset_id"] = avatarDataset(t, a.sql)
	if _, err := a.mongo.Collection("avatar_storage_owner").InsertOne(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := profile.NewAvatars(a.mongo).Reap(ctx, a.sql); err != nil {
		t.Fatal(err)
	}
	check(a, a.orphan, 0)
	check(b, b.orphan, 1)
	if err := profile.NewAvatars(b.mongo).Reap(ctx, b.sql); err != nil {
		t.Fatal(err)
	}
	check(b, b.orphan, 0)
	for _, f := range []avatarFixture{a, b} {
		for _, id := range []uuid.UUID{f.live, f.recent, f.legacy} {
			check(f, id, 1)
		}
	}
	t.Log("both mismatched pairs and the missing marker preserved every blob; each matched pair removed only its own expired orphan")
}

func TestM3ProfileMongoAndDisplayNameFiltering(t *testing.T) {
	f := newM3Fixture(t)
	db := avatarMongo(t, f.s.db)
	f.s.avatars = profile.NewAvatars(db)
	f.s.rebuild(t)
	a, b := f.register(t, "profile-a"), f.register(t, "profile-b")
	f.lifecycle(t, a.ID, "", "configure", "1", map[string]any{"sync_display_name": true, "streams": map[string]any{"platform_profile": map[string]any{"read": []string{"display_name"}, "subscribe": []string{"display_name"}}}}, 200)
	before := f.admit(t, a, "profile-a")
	start := startStream(t, f, a.AppCredential, "platform_profile")
	f.admit(t, b, "profile-b")
	var self, manager profile.View
	getProfile := func(client *http.Client, out *profile.View) {
		t.Helper()
		requestJSON(t, client, f.s.origin, "GET", "/v1/profile", "", nil, out, 200)
	}
	getProfile(f.user, &self)
	getProfile(f.admin, &manager)
	verifyAudit := func(request, actor, subject, scope uuid.UUID, outcome, code string) {
		t.Helper()
		if count(t, f.s.db, `SELECT COUNT(*) FROM audit_entry WHERE request_id=? AND actor_id=? AND subject_id=?
			AND scope_org_id <=> ? AND outcome=? AND result_code=?`, request[:], actor[:], subject[:], dbx.NullableID(scope), outcome, code) != 1 {
			t.Fatalf("request %s did not preserve its verified actor, subject, scope and code %s", request, code)
		}
	}
	staleBody, _ := json.Marshal(map[string]string{"display_name": "Stale display name", "expected_version": fmt.Sprint(self.Version + 1)})
	conflictRequest := assertBusinessError(t, resourceRequest(t, f.user, f.s.origin, "PATCH", "/v1/profile/display-name", "", "",
		uuid.NewString(), "application/json", staleBody), 409, "VERSION_CONFLICT")
	verifyAudit(conflictRequest, f.owner.ID, f.owner.ID, uuid.Nil, "denied", "VERSION_CONFLICT")
	var admin platform.Me
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/me", "", nil, &admin, 200)
	deniedBody, _ := json.Marshal(map[string]any{"state": "active", "frozen": true, "expected_version": fmt.Sprint(manager.Version),
		"acting_org_id": f.owner.Base, "reason": "Synthetic scope check"})
	deniedPath := "/v1/management/accounts/" + admin.ID.String() + "/status"
	deniedRequest := assertBusinessError(t, resourceRequest(t, f.user, f.s.origin, "POST", deniedPath, "", "", uuid.NewString(),
		"application/json", deniedBody), 403, "ACCESS_DENIED")
	verifyAudit(deniedRequest, f.owner.ID, admin.ID, f.owner.Base, "denied", "ACCESS_DENIED")
	phone := "010-555-0100"
	for _, example := range []struct {
		client *http.Client
		v      uint64
	}{{f.user, self.Version}, {f.admin, manager.Version}} {
		requestJSON(t, example.client, f.s.origin, "PATCH", "/v1/profile/phone", "", map[string]any{
			"phone": " " + phone + " ", "expected_version": fmt.Sprint(example.v),
		}, nil, 200)
	}
	getProfile(f.user, &self)
	if self.Phone == nil || *self.Phone != phone {
		t.Fatal("phone trim or duplicate handling failed")
	}
	requestJSON(t, f.user, f.s.origin, "PATCH", "/v1/profile/phone", "", map[string]any{
		"phone": nil, "expected_version": fmt.Sprint(self.Version),
	}, nil, 200)
	getProfile(f.user, &self)
	if self.Phone != nil {
		t.Fatal("phone null did not clear")
	}
	requestJSON(t, f.user, f.s.origin, "PATCH", "/v1/profile/display-name", "", map[string]any{
		"display_name": "M3 synced name", "expected_version": fmt.Sprint(self.Version),
	}, nil, 200)
	getProfile(f.user, &self)
	const path = "/v1/profile/avatar"
	imageVersion := func() string { return fmt.Sprintf("%q", fmt.Sprint(self.Version)) }
	avatar := func(client *http.Client, method, key, media string, data []byte) *http.Response {
		t.Helper()
		return resourceRequest(t, client, f.s.origin, method, path, "", imageVersion(), key, media, data)
	}
	assertStatus(t, avatar(f.user, "GET", "", "", nil), 204)
	assertStatus(t, avatar(f.user, "PUT", uuid.NewString(), "image/png", []byte("not a PNG")), 415)
	pngBytes := samplePNG(t, 25)
	key := uuid.NewString()
	assertStatus(t, avatar(f.user, "PUT", key, "image/png", pngBytes), 200)
	assertStatus(t, avatar(f.user, "PUT", key, "image/png", pngBytes), 200)
	getProfile(f.user, &self)
	if !self.HasAvatar {
		t.Fatal("avatar pointer not available after successful write")
	}
	assertStatus(t, avatar(f.user, "GET", "", "", nil), 200)
	assertStatus(t, avatar(f.admin, "GET", "", "", nil), 204)
	roster := func() []byte {
		t.Helper()
		var page platform.RosterPage
		requestJSON(t, f.user, f.s.origin, "GET", "/v1/management/me/organizations/"+f.owner.Base.String()+"/members", "", nil, &page, 200)
		if len(page.Data) != 1 || page.Data[0].ID != f.owner.ID {
			t.Fatal("avatar lookup changed roster membership")
		}
		return page.Data[0].AvatarThumbnail
	}
	thumb := roster()
	info, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || info.Width != 10 || info.Height != 10 || len(thumb) > 3072 {
		t.Fatalf("expected a cropped JPEG thumbnail, got %d bytes: %v", len(thumb), err)
	}
	var accounts platform.MembersPage
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/accounts", "", nil, &accounts, 200)
	if len(accounts.Data) != 2 {
		t.Fatal("unexpected account fixture")
	}
	for _, account := range accounts.Data {
		var expected []byte
		if account.ID == f.owner.ID {
			expected = thumb
		}
		if !bytes.Equal(account.AvatarThumbnail, expected) {
			t.Fatal("thumbnail attached to wrong account")
		}
	}
	var duties []platform.Member
	requestJSON(t, f.user, f.s.origin, "GET", "/v1/management/duties?acting_org_id="+f.owner.Base.String(), "", nil, &duties, 200)
	if len(duties) != 1 || !bytes.Equal(duties[0].AvatarThumbnail, thumb) {
		t.Fatal("duty list omitted the current avatar")
	}
	assertStatus(t, resourceRequest(t, http.DefaultClient, f.s.origin, "GET", path, a.AppCredential, "", "", "", nil), 401)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := listener.Addr().String()
	listener.Close()
	offline, err := mongo.Connect(options.Client().ApplyURI("mongodb://" + endpoint))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = offline.Disconnect(context.Background()) })
	f.s.avatars = profile.NewAvatars(offline.Database(db.Name()))
	f.s.rebuild(t)
	if len(roster()) != 0 {
		t.Fatal("offline roster must omit thumbnails")
	}
	res := avatar(f.user, "GET", "", "", nil)
	if res.Header.Get("X-Avatar-State") != "unavailable" {
		t.Fatal("missing avatar degradation indicator")
	}
	assertStatus(t, res, 204)
	offlineRequest := assertBusinessError(t, avatar(f.user, "PUT", uuid.NewString(), "image/png", samplePNG(t, 30)), 503, "DEPENDENCY_UNAVAILABLE")
	verifyAudit(offlineRequest, f.owner.ID, f.owner.ID, uuid.Nil, "error", "DEPENDENCY_UNAVAILABLE")
	var current profile.View
	getProfile(f.user, &current)
	if current.Version != self.Version || !current.HasAvatar {
		t.Fatal("failed upload changed the MySQL pointer")
	}
	f.admit(t, a, "profile-a")
	f.s.avatars = profile.NewAvatars(db)
	f.s.rebuild(t)
	assertStatus(t, avatar(f.user, "GET", "", "", nil), 200)
	assertStatus(t, avatar(f.user, "DELETE", uuid.NewString(), "", nil), 200)
	assertStatus(t, avatar(f.user, "GET", "", "", nil), 204)
	if len(roster()) != 0 {
		t.Fatal("removed avatar still visible in the roster")
	}
	// Simulate the pre-003 strict validator on the isolated collection.
	if err := db.RunCommand(t.Context(), bson.D{
		{Key: "collMod", Value: "avatar_blob"},
		{Key: "validator", Value: bson.M{"thumbnail_jpeg": bson.M{"$exists": false}}},
	}).Err(); err != nil {
		t.Fatal(err)
	}
	getProfile(f.user, &self)
	assertStatus(t, avatar(f.user, "PUT", uuid.NewString(), "image/png", pngBytes), 200)
	assertStatus(t, avatar(f.user, "GET", "", "", nil), 200)
	if len(roster()) != 0 {
		t.Fatal("old validator must leave the original available without a thumbnail")
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM outbox_event") != 0 {
		t.Fatal("profile data entered security events")
	}
	var events application.StreamResult
	params := map[string]any{"epoch": start.Epoch, "authorization_version": start.Authorization}
	appCall(t, f.s, a.AppCredential, "POST", "/streams/platform_profile/pull", params, &events, 200)
	if len(events.Events) != 1 || events.Events[0].Type != "platform_profile_changed" || events.Events[0].Subject != before.Subject || len(events.Events[0].Fields) != 1 || events.Events[0].Fields[0] != "display_name" {
		t.Fatalf("profile projection %+v", events)
	}
	var snapshot application.Snapshot
	appCall(t, f.s, a.AppCredential, "POST", "/events/reconcile", map[string]string{"reason": "scheduled"}, &snapshot, 200)
	if len(snapshot.Items) != 1 || snapshot.Items[0].DisplayName != "M3 synced name" {
		t.Fatal("authorized display name missing from snapshot")
	}
	f.lifecycle(t, a.ID, "", "configure", "2", map[string]any{"sync_display_name": false}, 200)
	appCall(t, f.s, a.AppCredential, "POST", "/streams/platform_profile/pull", params, nil, 403)
	var stripped application.Snapshot
	appCall(t, f.s, a.AppCredential, "POST", "/events/reconcile", map[string]any{"snapshot_ref": snapshot.Ref, "offset": 0}, &stripped, 200)
	if len(stripped.Items) != 1 || stripped.Items[0].DisplayName != "" || stripped.Watermark != snapshot.Watermark {
		t.Fatal("existing baseline escaped the current field ACL")
	}
	t.Logf("persisted audit by request: version conflict=%s, access denied=%s, offline avatar=%s; original avatar readable after recovery",
		conflictRequest, deniedRequest, offlineRequest)
}

func TestP09DisplayNameAvatars(t *testing.T) {
	f := newM3Fixture(t)
	f.s.avatars = profile.NewAvatars(avatarMongo(t, f.s.db))
	f.s.rebuild(t)
	assertStatus(t, resourceRequest(t, f.user, f.s.origin, "PUT", "/v1/profile/avatar", "",
		fmt.Sprintf(`"%d"`, f.owner.Version), uuid.NewString(), "image/png", samplePNG(t, 25)), 200)
	var page platform.MembersPage
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/accounts?q="+f.owner.ID.String(), "", nil, &page, 200)
	if len(page.Data) != 1 || len(page.Data[0].AvatarThumbnail) == 0 {
		t.Fatal("expected an uploaded avatar")
	}
	thumb := page.Data[0].AvatarThumbnail
	var handover []map[string]json.RawMessage
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/duties?target_org_id="+f.owner.Base.String(), "", nil, &handover, 200)
	encoded, _ := json.Marshal(thumb)
	if len(handover) != 1 || len(handover[0]) != 3 || !bytes.Equal(handover[0]["avatar_thumbnail"], encoded) {
		t.Fatal("expected the duty ID, name and thumbnail in the handover")
	}
	var approvals platform.Page[platform.RequestView]
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/requests/page?kind=bootstrap", "", nil, &approvals, 200)
	if len(approvals.Data) != 1 || !bytes.Equal(approvals.Data[0].AvatarThumbnail, thumb) {
		t.Fatal("approval did not pair the displayed applicant and avatar")
	}
	var details []platform.RequestView
	requestJSON(t, f.admin, f.s.origin, "GET", "/v1/management/requests?view=work&request_id="+approvals.Data[0].ID.String(), "", nil, &details, 200)
	if len(details) != 1 || !bytes.Equal(details[0].AvatarThumbnail, thumb) {
		t.Fatal("approval detail omitted applicant thumbnail")
	}
	// The viewer is in the same base, but has no relationship with the department.
	dept := p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "Open avatar roster")
	p06Member(t, f, dept, f.owner.ID)
	viewer := consolePerson(t, f, f.owner.Base, "Roster viewer")
	openPath := "/v1/management/directory/" + dept.String() + "/open-members"
	requestJSON(t, viewer.browser, f.s.origin, "GET", openPath, "", nil, nil, 403)
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/management/organizations/"+dept.String()+"/roster-visibility", "",
		map[string]any{"roster_open": true, "expected_version": "1", "reason": "Verify public avatar"}, nil, 200)
	var open platform.Page[map[string]json.RawMessage]
	requestJSON(t, viewer.browser, f.s.origin, "GET", openPath, "", nil, &open, 200)
	if len(open.Data) != 1 || len(open.Data[0]) != 2 || open.Data[0]["display_name"] == nil || !bytes.Equal(open.Data[0]["avatar_thumbnail"], encoded) {
		t.Fatal("open roster must only disclose the name and thumbnail")
	}
}
