package acceptance_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"open-auth/internal/authenticator/delivery"
	"open-auth/internal/authenticator/filebinding"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/profile"
)

func TestP11Migration(t *testing.T) {
	const file = "027_personnel.sql"
	db := databaseAtBaseline(t, file)
	base, id := uuid.New(), uuid.New()
	sqlExec(t, db, "INSERT INTO organization (id,kind,name,state) VALUES (?,'base','Synthetic','active')", base[:])
	sqlExec(t, db, `INSERT INTO account (id,home_base_id,login_name,display_name,state,created_at,hire_date,employee_number,version)
 VALUES(?,?,'demo','Fixture','pending',UTC_TIMESTAMP(6),'2011-01-01','00ab',4)`, id[:], base[:])
	applyMigration(t, db, file)
	sqlExec(t, db, "UPDATE personnel_candidate SET state='excluded' WHERE source_kind='staff'")
	applyMigration(t, db, file)
	if count(t, db, "SELECT baseline_version FROM schema_baseline") != 17 || count(t, db, "SELECT version FROM account WHERE id=?", id[:]) != 4 || count(t, db, "SELECT COUNT(*) FROM personnel_candidate WHERE state='pending'") != 1 || count(t, db, "SELECT COUNT(*) FROM personnel_candidate WHERE state='excluded' AND evidence->>'$.value'='00ab'") != 1 || count(t, db, "SELECT COUNT(*) FROM personnel_root") != 0 {
		t.Fatal("invalid migration")
	}
	for range 2 {
		applyMigration(t, db, "028_personnel_review.sql")
	}
	if count(t, db, "SELECT baseline_version FROM schema_baseline") != 18 ||
		count(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()
 AND table_name IN ('personnel_grant_transition','personnel_sharing_draft')`) != 2 ||
		count(t, db, "SELECT COUNT(*) FROM personnel_candidate") != 2 {
		t.Fatal("invalid upgrade from the first P11 candidate")
	}
}
func TestP11ContractAndFiles(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	db := avatarMongo(t, s.db)
	s.avatars = profile.NewAvatars(db)
	s.rebuild(t)
	h := setupHR(t, f)
	person := consolePerson(t, f, f.owner.Base, "Contract member")
	id, cid := person.id, uuid.New()
	c := &personnel.Contract{Number: "2026-A", Type: "primary", Hire: "2020-01-01", Position: "Operator", Period: personnel.Period{Kind: "indefinite", From: "2020-01-01"}, Trial: personnel.Period{Kind: "none"}}
	renewal := *c
	renewal.Number, renewal.Period.From, renewal.Previous = "2026-B", "2022-01-01", cid
	other := uuid.New()
	in := proposal(id, personnel.Fact{ID: id, Kind: "employment", From: c.Hire},
		personnel.Fact{ID: cid, Kind: "contract", Contract: c, From: c.Hire, Until: renewal.Period.From, Employment: id},
		personnel.Fact{ID: other, Kind: "contract", Contract: &renewal, From: renewal.Period.From, Employment: id})
	in.Base = f.owner.Base
	in.Grant = h.editID
	metadata := platform.FileInput{HRContext: in.HRContext, Person: id, Request: in.ID, Category: "contract", Object: cid, Name: "sample.png"}
	body := samplePNG(t, 32)
	fileKey := "p11-upload-fixture"
	fileCall := func(browser *http.Client, path string, b []byte) *http.Response {
		req, e := http.NewRequestWithContext(t.Context(), "POST", s.origin+"/v1/personnel/files/"+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		origin, _ := url.Parse(s.origin)
		for _, cookie := range browser.Jar.Cookies(origin) {
			if cookie.Name == "open_auth_csrf" {
				req.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		meta, _ := json.Marshal(metadata)
		req.Header.Set("Origin", s.origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", fileKey)
		if path == "upload" {
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("X-File-Metadata", base64.RawURLEncoding.EncodeToString(meta))
		}
		resp, e := browser.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		return resp
	}
	assertStatus(t, fileCall(h.editor.browser, "upload", []byte("invalid")), 400)
	assertStatus(t, fileCall(h.editor.browser, "upload", make([]byte, platform.MaxFile+1)), 413)
	var file, replay operation.Result
	readJSONResponse(t, fileCall(h.editor.browser, "upload", body), &file, 200)
	readJSONResponse(t, fileCall(h.editor.browser, "upload", body), &replay, 200)
	if file.ID != replay.ID {
		t.Fatal("upload replay")
	}
	ctx := t.Context()
	blobs := db.Collection("personnel_blob")
	invalidRequest := uuid.New()
	metadata.Person, metadata.Request, fileKey = uuid.Nil, invalidRequest, "p11-zero-person"
	assertStatus(t, fileCall(h.editor.browser, "upload", body), 403)
	if count(t, s.db, "SELECT COUNT(*) FROM personnel_file WHERE request_id=?", invalidRequest[:]) != 0 ||
		count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE action='personnel_file_upload'
 AND outcome='success' AND safe_details->>'$.personnel_request_id'=?`, invalidRequest.String()) != 0 {
		t.Fatal("invalid upload left metadata or a success audit")
	}
	if n, e := blobs.CountDocuments(ctx, bson.M{}); e != nil || n != 1 {
		t.Fatal("invalid upload wrote a document", n, e)
	}
	metadata.Person, metadata.Request = id, in.ID
	var unused operation.Result
	fileKey = "p11-unused-fixture"
	readJSONResponse(t, fileCall(h.editor.browser, "upload", body), &unused, 200)
	// Leave another draft open while the first one advances the personnel version.
	var draft operation.Result
	metadata.Request = uuid.New()
	fileKey = "p11-other-draft"
	readJSONResponse(t, fileCall(h.editor.browser, "upload", body), &draft, 200)
	in.Files = []uuid.UUID{file.ID}
	requestJSON(t, f.admin, s.origin, "POST", "/v1/personnel/preview", "", in, nil, 403)
	h.apply(t, f, in)
	query := platform.HRQuery{HRContext: in.HRContext, Request: in.ID, File: file.ID}
	b, _ := json.Marshal(query)
	assertStatus(t, fileCall(person.browser, "download", b), 403)
	res := fileCall(h.editor.browser, "download", b)
	defer res.Body.Close()
	got, e := io.ReadAll(res.Body)
	if e != nil || !bytes.Equal(got, body) || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("download status %d", res.StatusCode)
	}
	if count(t, s.db, "SELECT COUNT(*) FROM personnel_file WHERE bound AND revision=1") != 1 {
		t.Fatal("file revision")
	}
	badQuery := query
	badQuery.Person, badQuery.Revision = h.reviewer.id, 99
	bad, _ := json.Marshal(badQuery)
	assertStatus(t, fileCall(h.editor.browser, "download", bad), 409)
	if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE action='personnel_download' AND subject_id=?
 AND safe_details->>'$.personnel_request_id'=? AND safe_details->>'$.revision'='1'`, id[:], in.ID.String()) != 2 {
		t.Fatal("download audit is missing its verified subject or revision")
	}
	if count(t, s.db, `SELECT COUNT(*) FROM audit_entry WHERE action='personnel_file_upload'
 AND safe_details->>'$.file_id'=? AND safe_details->>'$.personnel_version'='0'`, file.ID.String()) != 1 {
		t.Fatal("upload audit is missing its file reference or version")
	}
	var revision []byte
	if e = s.db.QueryRow("SELECT facts FROM personnel_revision WHERE person_id=? AND version=1", id[:]).Scan(&revision); e != nil {
		t.Fatal(e)
	}
	sqlExec(t, s.db, "UPDATE personnel_revision SET facts=JSON_REMOVE(facts,'$[1]') WHERE person_id=? AND version=1", id[:])
	if count(t, s.db, `SELECT COUNT(*) FROM personnel_revision WHERE person_id=? AND version=1
 AND JSON_CONTAINS(facts,JSON_OBJECT('kind','contract','id',?))
 AND NOT JSON_CONTAINS(facts,JSON_OBJECT('kind','contract','id',?))`, id[:], other.String(), cid.String()) != 1 {
		t.Fatal("the exact bound contract was not removed from the first revision")
	}
	if _, err := s.avatars.VerifyDocuments(ctx, s.db); err == nil || !strings.Contains(err.Error(), file.ID.String()) {
		t.Fatal("restore verification failed to identify the missing historical contract", err)
	}
	if err := s.avatars.ReapDocuments(ctx, s.db); err == nil || !strings.Contains(err.Error(), file.ID.String()) {
		t.Fatal("cleanup failed to identify the missing historical contract", err)
	}
	sqlExec(t, s.db, "UPDATE personnel_revision SET facts=? WHERE person_id=? AND version=1", string(revision), id[:])
	if n, err := s.avatars.VerifyDocuments(ctx, s.db); err != nil || n != 3 {
		t.Fatal("restoring the exact historical contract did not restore verification", n, err)
	}
	_, e = blobs.UpdateMany(ctx, bson.M{}, bson.M{"$set": bson.M{"created_at": time.Now().Add(-25 * time.Hour)}})
	if e != nil {
		t.Fatal(e)
	}
	sqlExec(t, s.db, "UPDATE personnel_file SET created_at=UTC_TIMESTAMP(6)-INTERVAL 25 HOUR")
	// Both another valid contract on this request and a different file purpose
	// must fail restore validation, even if the body and revision still match.
	for _, change := range []struct {
		category string
		object   []byte
	}{{"contract", other[:]}, {"basis", nil}} {
		sqlExec(t, s.db, "UPDATE personnel_file SET category=?,object_id=? WHERE id=?", change.category, change.object, file.ID[:])
		if _, err := s.avatars.VerifyDocuments(ctx, s.db); err == nil || !bytes.Contains([]byte(err.Error()), []byte(file.ID.String())) {
			t.Fatal("missing corrupt file identification", err)
		}
		if err := s.avatars.ReapDocuments(ctx, s.db); err == nil {
			t.Fatal("cleanup accepted damaged file provenance")
		}
		sqlExec(t, s.db, "UPDATE personnel_file SET category='contract',object_id=? WHERE id=?", cid[:], file.ID[:])
	}
	// The previous format has an upload purpose but no per-file contract
	// identifier. Only a unique contract on the request is reconstructible.
	var original []byte
	if err := s.db.QueryRow("SELECT proposal FROM personnel_request WHERE id=?", in.ID[:]).Scan(&original); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, s.db, "UPDATE personnel_request SET proposal=JSON_REMOVE(proposal,'$.file_bindings') WHERE id=?", in.ID[:])
	if _, err := s.avatars.VerifyDocuments(ctx, s.db); err == nil {
		t.Fatal("accepted an ambiguous legacy contract link")
	}
	if updated, remaining, err := filebinding.Backfill(ctx, s.db); err != nil || updated != 0 || remaining != 1 {
		t.Fatal("backfill did not report the ambiguous legacy proposal", updated, remaining, err)
	}
	sqlExec(t, s.db, "UPDATE personnel_request SET proposal=JSON_REMOVE(proposal,'$.changes[2]') WHERE id=?", in.ID[:])
	if _, err := s.avatars.VerifyDocuments(ctx, s.db); err != nil {
		t.Fatal("could not reconstruct an audited legacy contract link", err)
	}
	if updated, remaining, err := filebinding.Backfill(ctx, s.db); err != nil || updated != 1 || remaining != 0 {
		t.Fatal("backfill did not persist a unique audited legacy binding", updated, remaining, err)
	}
	if updated, remaining, err := filebinding.Backfill(ctx, s.db); err != nil || updated != 0 || remaining != 0 {
		t.Fatal("backfill replay changed a persisted binding", updated, remaining, err)
	}
	sqlExec(t, s.db, "UPDATE personnel_request SET proposal=JSON_REMOVE(proposal,'$.file_bindings') WHERE id=?", in.ID[:])
	sqlExec(t, s.db, `UPDATE audit_entry SET occurred_at=TIMESTAMPADD(DAY,-366,occurred_at),retain_until=TIMESTAMPADD(DAY,-366,retain_until)
 WHERE action='personnel_file_upload' AND safe_details->>'$.file_id'=?`, file.ID.String())
	if err := (delivery.Worker{DB: s.db}).Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if count(t, s.db, "SELECT COUNT(*) FROM audit_entry WHERE action='personnel_file_upload' AND safe_details->>'$.file_id'=?", file.ID.String()) != 0 {
		t.Fatal("the original upload audit exceeded its scheduled retention")
	}
	if n, err := s.avatars.VerifyDocuments(ctx, s.db); err != nil || n != 3 {
		t.Fatal("the legacy binding did not survive audit pruning", n, err)
	}
	if err := s.avatars.ReapDocuments(ctx, s.db); err != nil {
		t.Fatal("cleanup rejected the persisted legacy binding", err)
	}
	sqlExec(t, s.db, "UPDATE personnel_request SET proposal=JSON_REMOVE(proposal,'$.file_bindings') WHERE id=?", in.ID[:])
	if _, err := s.avatars.VerifyDocuments(ctx, s.db); err == nil || !strings.Contains(err.Error(), file.ID.String()) {
		t.Fatal("verification accepted a legacy proposal with missing evidence", err)
	}
	if err := s.avatars.ReapDocuments(ctx, s.db); err == nil || !strings.Contains(err.Error(), file.ID.String()) {
		t.Fatal("cleanup accepted a legacy proposal with missing evidence", err)
	}
	sqlExec(t, s.db, "UPDATE personnel_request SET proposal=? WHERE id=?", string(original), in.ID[:])
	zeroFile := uuid.New()
	if e = s.avatars.StoreDocument(ctx, s.db, zeroFile, body); e != nil {
		t.Fatal(e)
	}
	sqlExec(t, s.db, `INSERT INTO personnel_file(id,person_id,uploader,request_id,category,object_id,name,content_type,size_bytes,digest,created_at)
 SELECT ?,?,?,?,'contract',object_id,name,content_type,size_bytes,digest,UTC_TIMESTAMP(6)-INTERVAL 25 HOUR FROM personnel_file WHERE id=?`,
		zeroFile[:], uuid.Nil[:], h.editor.id[:], invalidRequest[:], file.ID[:])
	if _, err := s.avatars.VerifyDocuments(ctx, s.db); err == nil || !strings.Contains(err.Error(), zeroFile.String()) {
		t.Fatal("verification did not locate legacy metadata with no person", err)
	}
	if e = s.avatars.ReapDocuments(ctx, s.db); e != nil {
		t.Fatal(e)
	}
	if got, err := s.avatars.Document(ctx, s.db, zeroFile); err != nil || !bytes.Equal(got, body) {
		t.Fatal("cleanup removed the recent legacy body", err)
	}
	if _, e = blobs.UpdateOne(ctx, bson.M{"_id": bson.Binary{Subtype: 4, Data: zeroFile[:]}},
		bson.M{"$set": bson.M{"created_at": time.Now().Add(-25 * time.Hour)}}); e != nil {
		t.Fatal(e)
	}
	if e = s.avatars.ReapDocuments(ctx, s.db); e != nil {
		t.Fatal(e)
	}
	if _, err := s.avatars.Document(ctx, s.db, zeroFile); err == nil ||
		count(t, s.db, "SELECT COUNT(*) FROM personnel_file WHERE id=?", zeroFile[:]) != 0 {
		t.Fatal("cleanup retained aged legacy metadata or body without a person")
	}
	drafts := platform.HRQuery{View: "draft_files", HRContext: in.HRContext, Person: id, Request: uuid.New()}
	var page platform.Page[platform.RemoveFile]
	requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/query", "", drafts, &page, 200)
	if len(page.Data) != 1 || page.Data[0].ID != draft.ID || page.Data[0].Request != metadata.Request || page.Data[0].Object != cid {
		t.Fatal("could not recover the unsubmitted draft after aging", page)
	}
	remove := page.Data[0]
	remove.HRContext, remove.Person = in.HRContext, id
	remove.Grant = h.reviewID
	requestJSON(t, h.reviewer.browser, s.origin, "POST", "/v1/personnel/files/remove", "", remove, nil, 403)
	remove.Grant = h.editID
	sqlExec(t, s.db, "UPDATE personnel_grant SET state='paused' WHERE id=?", h.editID[:])
	requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/query", "", drafts, nil, 403)
	requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/files/remove", "", remove, nil, 403)
	sqlExec(t, s.db, "UPDATE personnel_grant SET state='active' WHERE id=?", h.editID[:])
	requestJSON(t, h.editor.browser, s.origin, "POST", "/v1/personnel/files/remove", "", remove, nil, 200)
	if count(t, s.db, "SELECT COUNT(*) FROM audit_entry WHERE action='personnel_file_remove' AND outcome='success' AND safe_details->>'$.personnel_version'='1' AND safe_details->>'$.file_id'=?", draft.ID.String()) != 1 {
		t.Fatal("missing stale draft removal audit")
	}
	sqlExec(t, s.db, "CREATE TABLE p11_file_backup AS SELECT * FROM personnel_file WHERE id=?", file.ID[:])
	sqlExec(t, s.db, "DELETE FROM personnel_file WHERE id=?", file.ID[:])
	if _, e = s.avatars.VerifyDocuments(ctx, s.db); e == nil {
		t.Fatal("accepted an application reference without metadata")
	}
	if e = s.avatars.ReapDocuments(ctx, s.db); e == nil {
		t.Fatal("cleanup proceeded with inconsistent references")
	}
	if _, e = s.avatars.Document(ctx, s.db, file.ID); e != nil {
		t.Fatal("cleanup removed referenced content", e)
	}
	sqlExec(t, s.db, "INSERT INTO personnel_file SELECT * FROM p11_file_backup")
	if e = s.avatars.ReapDocuments(ctx, s.db); e != nil {
		t.Fatal(e)
	}
	if count(t, s.db, "SELECT COUNT(*) FROM personnel_file WHERE id=?", unused.ID[:]) != 0 {
		t.Fatal("unselected staged upload was retained")
	}
	if n, e := blobs.CountDocuments(ctx, bson.M{}); e != nil || n != 1 {
		t.Fatal("unexpected retained document count", n, e)
	}
	if n, e := s.avatars.VerifyDocuments(t.Context(), s.db); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	if release := os.Getenv("P11_CANDIDATE_RELEASE"); release != "" {
		t.Run("paired restore", func(t *testing.T) { p11RestoreFiles(t, s, db, release) })
	}
	sqlExec(t, s.db, "UPDATE personnel_file SET size_bytes=size_bytes+1")
	if _, e := s.avatars.VerifyDocuments(t.Context(), s.db); e == nil {
		t.Fatal("accepted corrupt reference")
	}
	if e = s.avatars.ReapDocuments(t.Context(), s.db); e != nil {
		t.Fatal(e)
	}
}

func TestP11Scheduled(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	person := consolePerson(t, f, base, "Scheduled")
	in := proposal(person.id, personnel.Fact{ID: person.id, Kind: "employment", From: "2020-01-01"})
	in.Effective = time.Now().UTC().Truncate(time.Microsecond).Add(2 * time.Second)
	if out := h.apply(t, f, in); out.State != "scheduled" || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_root") != 0 {
		t.Fatal("early activation", out)
	}
	time.Sleep(time.Until(in.Effective) + 10*time.Millisecond)
	done := make(chan error, 2)
	for range 2 {
		go func() { _, e := f.s.platform.ProcessPersonnel(t.Context()); done <- e }()
	}
	for range 2 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_revision WHERE request_id=?", in.ID[:]) != 1 || p11SelfDate(t, f, person.browser) != "2020-01-01" {
		t.Fatal("duplicate or missing revision")
	}
}

func TestP11DirectPositionAndGrantLoss(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	base := f.owner.Base
	person := consolePerson(t, f, base, "Position holder")
	id := person.id
	h.employment(t, f, id, "2020-01-01")
	source := p06Organization(t, f, base, f.owner.ID, "department", "HR source")
	mid := p06Member(t, f, source, id)
	var ws platform.HRWorkspace
	requestJSON(t, f.user, f.s.origin, "GET", "/v1/personnel/workspace", "", nil, &ws, 200)
	var bound, upper platform.HRContext
	for _, d := range ws.Duties {
		if d.Org == source {
			bound = d
		}
		if d.Org == base {
			upper = d
		}
	}
	if bound.Duty == uuid.Nil || upper.Duty == uuid.Nil {
		t.Fatal("duties missing")
	}
	path := "/v1/management/organizations/" + base.String() + "/positions"
	var entry operation.Result
	requestJSON(t, f.user, f.s.origin, "POST", path, "", map[string]any{"code": "HR-POS", "name": "Operator", "enabled": true, "reason": "Test position"}, &entry, 200)
	change := personnel.Fact{ID: uuid.New(), Kind: "position", Org: source, Membership: mid, Position: entry.ID, Dictionary: 1, From: time.Now().UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)}
	in := proposal(id, change)
	in.Version = 1
	in.HRContext = upper
	var preview platform.Preview
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/personnel/preview", "", in, nil, 403)
	in.HRContext = bound
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/personnel/preview", "", in, nil, 403)
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/personnel/preview", "", in, &preview, 200)
	in.Preview = preview.Token
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
	var tasks platform.Page[platform.HRRequest]
	query := platform.HRQuery{View: "tasks", Request: in.ID, HRContext: platform.HRContext{Base: base, Grant: h.reviewID}}
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", query, &tasks, 200)
	if len(tasks.Data) != 1 || tasks.Data[0].Impact == nil || tasks.Data[0].Impact.After[0].Value != "Operator" {
		t.Fatal("review impact missing")
	}
	var summary platform.WorkbenchSummary
	requestJSON(t, h.reviewer.browser, f.s.origin, "GET", "/v1/management/summary?scope=personal", "", nil, &summary, 200)
	if summary.Counts["personnel_actionable"] != 1 {
		t.Fatal(summary)
	}
	decide := platform.HRDecision{ID: in.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "Review position"}
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/personnel/decide", "", decide, nil, 403)
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", decide, nil, 200)
	requestJSON(t, f.user, f.s.origin, "POST", path, "", map[string]any{"position_id": entry.ID, "name": "Updated", "enabled": false, "expected_version": "1", "reason": "Retire position"}, nil, 200)
	var view platform.Page[platform.HRPerson]
	requestJSON(t, person.browser, f.s.origin, "POST", "/v1/personnel/query", "", map[string]string{"view": "self"}, &view, 200)
	raw, _ := json.Marshal(view)
	if !bytes.Contains(raw, []byte("Operator")) || bytes.Contains(raw, []byte("Updated")) {
		t.Fatal("dictionary mutated historic appointment")
	}
	revoke := platform.GrantWrite{Action: "revoke", Reason: "End assignment", HRGrant: platform.HRGrant{Role: "lead", Base: base, ID: h.leadID, Account: h.lead.id, Version: 1}}
	requestJSON(t, f.admin, f.s.origin, "POST", "/v1/personnel/grants", "", revoke, nil, 403)
	requestJSON(t, f.user, f.s.origin, "POST", "/v1/personnel/grants", "", revoke, nil, 200)
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", query, nil, 403)
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_grant WHERE state='paused' AND authority=?", h.leadID[:]) != 2 {
		t.Fatal("delegations survived revocation")
	}
}

func TestP11StaffConflict(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	proposals := []platform.Proposal{}
	for i, value := range []string{"00a", "00A"} {
		var person operation.Result
		requestJSON(t, f.user, f.s.origin, "POST", "/v1/management/accounts", "", map[string]any{"acting_org_id": f.owner.Base, "display_name": "Holder " + value, "reason": "P11 conflict"}, &person, 200)
		in := proposal(person.ID, personnel.Fact{ID: person.ID, Kind: "employment", From: "2018-01-01"}, personnel.Fact{ID: uuid.New(), Kind: "staff", Employment: person.ID, Value: value, From: "2018-01-01"})
		in.Base = f.owner.Base
		in.Grant = h.editID
		if i == 0 {
			in.Effective = time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		}
		var preview platform.Preview
		requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", in, &preview, 200)
		in.Preview = preview.Token
		requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
		proposals = append(proposals, in)
	}
	for i, v := range proposals {
		d := platform.HRDecision{ID: v.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "Verify staff number"}
		requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, []int{200, 409}[i])
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_root") != 0 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_request WHERE state='scheduled'") != 1 {
		t.Fatal("reservation did not protect staff number")
	}
	q := platform.HRQuery{View: "tasks", HRContext: platform.HRContext{Base: f.owner.Base, Grant: h.reviewID}}
	var tasks platform.Page[platform.HRRequest]
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", q, &tasks, 200)
	if len(tasks.Data) != 1 || tasks.Data[0].In.ID != proposals[1].ID || tasks.Data[0].Impact != nil {
		t.Fatal("expected only the pending request in the task list")
	}
	q.Request = proposals[1].ID
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/query", "", q, &tasks, 200)
	if len(tasks.Data) != 1 {
		t.Fatal("missing conflicting task")
	}
	impact := tasks.Data[0].Impact
	if impact == nil || impact.Conflict != "staff_occupied" || impact.Token != "" || len(impact.Before) != 0 || len(impact.After) != 2 || impact.After[1].Value != "00A" {
		t.Fatalf("unexpected conflict comparison: %+v", impact)
	}
	d := platform.HRDecision{ID: q.Request, Grant: h.reviewID, Version: 1, Decision: "reject", Reason: "Conflicting reservation"}
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, 200)
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_request WHERE id=? AND state='rejected'", q.Request[:]) != 1 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_task WHERE request_id=?", q.Request[:]) != 0 {
		t.Fatal("conflicting task not closed")
	}
}

func TestP11SuspensionAndPreviewBinding(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	member := consolePerson(t, f, f.owner.Base, "Verify suspension")
	in := proposal(member.id, personnel.Fact{ID: member.id, Kind: "employment", From: "2017-03-04"})
	in.Grant = h.editID
	in.Base = f.owner.Base
	var v platform.Preview
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", in, &v, 200)
	in.Preview = v.Token
	tampered := in
	tampered.Basis = "Different material"
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", tampered, nil, 409)
	requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_task WHERE request_id=?", in.ID[:]) != 1 {
		t.Fatal("missing task")
	}
	for _, freeze := range []bool{true, false} {
		version := p08Member(t, f, f.admin, uuid.Nil, h.lead.id).Version
		requestJSON(t, f.admin, f.s.origin, "POST", memberEndpoint+h.lead.id.String()+"/status", "", map[string]any{"state": "active", "frozen": freeze, "immediate": freeze, "expected_version": fmt.Sprint(version), "reason": "Test suspension"}, nil, 200)
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_task WHERE request_id=?", in.ID[:]) != 0 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_request WHERE id=? AND state='invalid'", in.ID[:]) != 1 {
		t.Fatal("stale grant left request active")
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_grant WHERE authority=? AND state='paused'", h.leadID[:]) != 2 {
		t.Fatal("restoring lead silently restored delegations")
	}
	d := platform.HRDecision{ID: in.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "stale review"}
	requestJSON(t, h.reviewer.browser, f.s.origin, "POST", "/v1/personnel/decide", "", d, nil, 403)
}

func TestP11ReviewOutcomes(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	member := consolePerson(t, f, f.owner.Base, "Concurrent decisions")
	submit := func() platform.HRDecision {
		in := proposal(member.id, personnel.Fact{ID: member.id, Kind: "employment", From: "2018-01-01"})
		in.Grant = h.editID
		in.Base = f.owner.Base
		var v platform.Preview
		requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/preview", "", in, &v, 200)
		in.Preview = v.Token
		requestJSON(t, h.editor.browser, f.s.origin, "POST", "/v1/personnel/submit", "", in, nil, 200)
		return platform.HRDecision{ID: in.ID, Grant: h.reviewID, Version: 1, Decision: "approve", Reason: "verification"}
	}
	const path = "/v1/personnel/decide"
	for _, result := range []string{"withdrawn", "rejected", "expired"} {
		d := submit()
		requestJSON(t, h.editor.browser, f.s.origin, "POST", path, "", d, nil, 403)
		switch result {
		case "withdrawn":
			d.Decision = "withdraw"
			d.Grant = uuid.Nil
			requestJSON(t, h.editor.browser, f.s.origin, "POST", path, "", d, nil, 200)
		case "rejected":
			d.Decision = "reject"
			requestJSON(t, h.reviewer.browser, f.s.origin, "POST", path, "", d, nil, 200)
		case "expired":
			sqlExec(t, f.s.db, "UPDATE personnel_request SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE id=?", d.ID[:])
			if _, e := f.s.platform.ProcessPersonnel(t.Context()); e != nil {
				t.Fatal(e)
			}
		}
		if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_request WHERE state=? AND id=?", result, d.ID[:]) != 1 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_task") != 0 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_revision") != 0 {
			t.Fatal(result)
		}
	}
	d := submit()
	payload, _ := json.Marshal(d)
	codes := make(chan int, 2)
	start := make(chan struct{})
	for range 2 {
		req, e := http.NewRequestWithContext(t.Context(), "POST", f.s.origin+path, bytes.NewReader(payload))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		req.Header.Set("Origin", f.s.origin)
		req.Header.Set("X-CSRF-Token", browserCookie(h.reviewer.browser, f.s.origin, "open_auth_csrf"))
		go func() {
			<-start
			res, e := h.reviewer.browser.Do(req)
			if e != nil {
				codes <- 0
				return
			}
			res.Body.Close()
			codes <- res.StatusCode
		}()
	}
	close(start)
	a, b := <-codes, <-codes
	if min(a, b) != 200 || max(a, b) != 409 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_revision WHERE request_id=?", d.ID[:]) != 1 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_task") != 0 {
		t.Fatal("double approval", a, b)
	}
}

func TestP11MissingFileDoesNotStarveQueue(t *testing.T) {
	f := newM3Fixture(t)
	h := setupHR(t, f)
	var blocked uuid.UUID
	for i := range 2 {
		var person operation.Result
		requestJSON(t, f.user, f.s.origin, "POST", "/v1/management/accounts", "", map[string]any{"acting_org_id": f.owner.Base, "display_name": fmt.Sprintf("scheduled %d", i), "reason": "queue recovery"}, &person, 200)
		in := proposal(person.ID, personnel.Fact{ID: person.ID, Kind: "employment", From: "2020-01-01"})
		in.Effective = time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
		if out := h.apply(t, f, in); out.State != "scheduled" {
			t.Fatal(out)
		}
		if i == 0 {
			blocked = in.ID
			// Inject a missing binding as found after an incomplete restore.
			sqlExec(t, f.s.db, "UPDATE personnel_request SET proposal=JSON_SET(proposal,'$.files',JSON_ARRAY(?)),effective_at=UTC_TIMESTAMP(6)-INTERVAL 1 MINUTE WHERE id=?", uuid.NewString(), in.ID[:])
		} else {
			sqlExec(t, f.s.db, "UPDATE personnel_request SET effective_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE id=?", in.ID[:])
		}
	}
	if _, err := f.s.platform.ProcessPersonnel(t.Context()); err == nil {
		t.Fatal("missing binding was ignored")
	}
	if ok, err := f.s.platform.ProcessPersonnel(t.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if count(t, f.s.db, "SELECT COUNT(*) FROM personnel_request WHERE state='scheduled' AND file_retry_at IS NOT NULL AND id=?", blocked[:]) != 1 || count(t, f.s.db, "SELECT COUNT(*) FROM personnel_revision WHERE request_id<>?", blocked[:]) != 1 {
		t.Fatal("queue stalled")
	}
}
