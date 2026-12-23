package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/personnel"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/dbx"
	"open-auth/internal/engine"
)

const MaxFile = 10 << 20
const maxRequestFiles = 20

type FileInput struct {
	HRContext
	Person   uuid.UUID `json:"person_id"`
	Request  uuid.UUID `json:"request_id"`
	Category string    `json:"category"`
	Object   uuid.UUID `json:"object_id,omitzero"`
	Name     string    `json:"name"`
	Version  uint64    `json:"expected_version,string"`
}
type HRFile struct {
	ID       uuid.UUID `json:"file_id"`
	Category string    `json:"category"`
	Name     string    `json:"name"`
	Size     int       `json:"size"`
	Digest   string    `json:"sha256"`
	Media    string    `json:"content_type"`
	Revision uint64    `json:"revision,string"`
	Object   uuid.UUID `json:"object_id,omitzero"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// These checks identify the declared container. Files are always served as
// downloads and never executed or rendered by the platform.
func pdfContainer(b []byte) bool {
	b = bytes.TrimSpace(b)
	if len(b) < 12 || !bytes.HasPrefix(b, []byte("%PDF-")) || (b[5] != '1' && b[5] != '2') || b[6] != '.' || b[7] < '0' || b[7] > '9' || !bytes.HasSuffix(b, []byte("%%EOF")) {
		return false
	}
	i := bytes.LastIndex(b, []byte("startxref"))
	if i < 8 || !bytes.Contains(b[:i], []byte("endobj")) {
		return false
	}
	offset, e := strconv.Atoi(string(bytes.TrimSpace(b[i+len("startxref") : len(b)-5])))
	if e != nil || offset < 8 || offset >= i {
		return false
	}
	x := b[offset:i]
	// Classical cross-reference table or PDF 1.5+ indirect XRef stream.
	if bytes.HasPrefix(x, []byte("xref")) {
		return bytes.Contains(x, []byte("trailer")) && bytes.Contains(x, []byte("/Root"))
	}
	return bytes.Contains(x, []byte(" obj")) && bytes.Contains(x, []byte("/XRef")) && bytes.Contains(x, []byte("stream"))
}
func docxPart(name string, data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	root, matched := false, false
	for {
		tok, e := d.Token()
		if e == io.EOF {
			return depth == 0 && matched
		}
		if e != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if root {
					return false
				}
				root = true
				if name == "word/document.xml" {
					if t.Name.Local != "document" || (t.Name.Space != "http://schemas.openxmlformats.org/wordprocessingml/2006/main" && t.Name.Space != "http://purl.oclc.org/ooxml/wordprocessingml/main") {
						return false
					}
				} else if t.Name.Local != "Types" || t.Name.Space != "http://schemas.openxmlformats.org/package/2006/content-types" {
					return false
				}
			} else if depth == 1 && name == "word/document.xml" && t.Name.Local == "body" {
				matched = true
			} else if depth == 1 && name == "[Content_Types].xml" && t.Name.Local == "Override" {
				var part, kind string
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "PartName":
						part = attr.Value
					case "ContentType":
						kind = attr.Value
					}
				}
				if part == "/word/document.xml" && kind == "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml" {
					matched = true
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) != 0 {
				return false
			}
		case xml.Directive:
			return false
		}
	}
}
func fileType(name string, b []byte) string {
	if len(b) == 0 || len(b) > MaxFile || len(name) > 255 || strings.ContainsAny(name, "/\\\r\n\x00") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		if pdfContainer(b) {
			return "application/pdf"
		}
	case ".png", ".jpeg", ".jpg":
		c, k, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil || int64(c.Width)*int64(c.Height) > 32000000 || (k == "png") != (strings.ToLower(filepath.Ext(name)) == ".png") {
			return ""
		}
		if _, _, e = image.Decode(bytes.NewReader(b)); e == nil && (k == "png" || k == "jpeg") {
			return "image/" + k
		}
	case ".docx":
		z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if e != nil || len(z.File) > 2048 {
			return ""
		}
		for _, part := range []string{"[Content_Types].xml", "word/document.xml"} {
			f, e := z.Open(part)
			if e != nil {
				return ""
			}
			data, e := io.ReadAll(io.LimitReader(f, 8<<20))
			f.Close()
			if e != nil || len(data) >= 8<<20 || !docxPart(part, data) {
				return ""
			}
		}
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	return ""
}
func validFileSet(groups ...[]uuid.UUID) bool {
	seen := make(map[uuid.UUID]struct{}, maxRequestFiles)
	for _, group := range groups {
		for _, id := range group {
			if _, duplicate := seen[id]; duplicate || id == uuid.Nil || len(seen) == maxRequestFiles {
				return false
			}
			seen[id] = struct{}{}
		}
	}
	return true
}

func (p *Service) verifyFiles(ctx context.Context, request uuid.UUID, files []uuid.UUID) error {
	for _, id := range files {
		var size int
		var hash string
		if e := p.db.QueryRowContext(ctx, "SELECT size_bytes,digest FROM personnel_file WHERE id=? AND request_id=?", id[:], request[:]).Scan(&size, &hash); e != nil {
			return operation.DomainError(e)
		}
		data, e := p.Blobs.Document(ctx, p.db, id)
		if e != nil || len(data) != size || digest(data) != hash {
			return errors.New("document verification unavailable")
		}
	}
	return nil
}

type boundFile struct {
	Category string    `json:"category"`
	Object   uuid.UUID `json:"object_id,omitzero"`
}

func bindFiles(ctx context.Context, tx *sql.Tx, in Proposal, who uuid.UUID, ids []uuid.UUID, decision bool) (map[string]boundFile, error) {
	bindings := make(map[string]boundFile, len(ids))
	for _, id := range ids {
		var category string
		var object uuid.UUID
		if e := tx.QueryRowContext(ctx, "SELECT category,object_id FROM personnel_file WHERE id=? AND uploader=? AND request_id=? AND person_id=? AND NOT bound FOR UPDATE", id[:], who[:], in.ID[:], in.Person[:]).Scan(&category, &object); e != nil {
			return nil, operation.DomainError(e)
		}
		if (category == "decision") != decision || (category == "contract") != (object != uuid.Nil) {
			return nil, authenticator.ErrForbidden
		}
		if category == "contract" && !slices.ContainsFunc(in.Changes, func(f personnel.Fact) bool { return f.Kind == "contract" && f.ID == object }) {
			return nil, authenticator.ErrForbidden
		}
		bindings[id.String()] = boundFile{Category: category, Object: object}
		if _, e := tx.ExecContext(ctx, "UPDATE personnel_file SET bound=TRUE WHERE id=?", id[:]); e != nil {
			return nil, e
		}
	}
	return bindings, nil
}
func checkFileWrite(ctx context.Context, tx *sql.Tx, a session.Actor, in FileInput, remove *uuid.UUID, audit *dbx.AuditFields) error {
	// Upload checks in two transactions. Use the latest verification for the audit.
	audit.ScopeOrg, audit.Subject, audit.SafeDetails = uuid.Nil, uuid.Nil, nil
	if in.Request == uuid.Nil || in.Person == uuid.Nil || in.Person == a.ID || !slices.Contains([]string{"sample", "contract", "basis", "decision"}, in.Category) {
		return authenticator.ErrForbidden
	}
	if remove == nil && in.Category != "contract" && in.Object != uuid.Nil {
		return engine.ErrInput
	}
	if e := lockHR(ctx, tx, a, in.Base, in.Person); e != nil {
		return e
	}
	// The locked account establishes the subject and base even when its file
	// operation is denied. Keep unverified references as requested values.
	audit.ScopeOrg, audit.Subject = in.Base, in.Person
	audit.SafeDetails = map[string]any{
		"requested_personnel_request_id": in.Request,
		"expected_version":               in.Version, "category": in.Category, "required_fields": []string{"files"},
	}
	if remove != nil {
		audit.SafeDetails["requested_file_id"] = *remove
	}
	if in.Category == "contract" {
		audit.SafeDetails["required_fields"] = []string{"files", "contract"}
	}
	g, e := auditedHRGrant(ctx, tx, a.ID, in.Base, in.Grant, audit)
	if e != nil || !includes(g.Scope.Fields, []string{"files"}) || g.Scope.Org != uuid.Nil || in.Category == "contract" && (!slices.Contains(g.Scope.Fields, "contract") || in.Object == uuid.Nil) {
		return authenticator.ErrForbidden
	}
	if in.Category == "decision" {
		r, e := readHRRequest(ctx, tx, in.Request)
		if e != nil || r.In.Base != in.Base || r.In.Person != in.Person {
			return authenticator.ErrForbidden
		}
		audit.SafeDetails["personnel_request_id"] = in.Request
		audit.SafeDetails["request_version"] = r.Version
		if r.Applicant == a.ID || r.State != "pending" || r.Version != in.Version {
			return authenticator.ErrForbidden
		}
		return r.In.authorized(ctx, tx, a.ID, in.Grant, true)
	}
	if g.Role != "editor" {
		return authenticator.ErrForbidden
	}
	var ok bool
	var version uint64
	if e = tx.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM personnel_request WHERE id=?), COALESCE((SELECT version FROM personnel_root WHERE person_id=?),0)", in.Request[:], in.Person[:]).Scan(&ok, &version); e != nil {
		return e
	}
	audit.SafeDetails["personnel_version"] = version
	if !ok || (remove == nil && version != in.Version) {
		return authenticator.ErrVersion
	}
	return nil
}
func (p *Service) UploadHR(ctx context.Context, a session.Actor, key string, in FileInput, data []byte) (operation.Result, error) {
	var out operation.Result
	audit := beginHRWriteAudit(ctx, a, "personnel_file_upload")
	media := fileType(in.Name, data)
	if media == "" {
		return out, engine.ErrInput
	}
	input := struct {
		FileInput
		Digest string
	}{in, digest(data)}
	check := func(ctx context.Context, tx *sql.Tx) error { return checkFileWrite(ctx, tx, a, in, nil, audit) }
	prior, e := p.Operations.HasReceipt(ctx, a.ID.String(), "personnel_file", key, input)
	if e != nil {
		return out, e
	}
	id := uuid.New()
	if !prior {
		tx, e := dbx.Begin(ctx, p.db)
		if e != nil {
			return out, e
		}
		e = check(ctx, tx)
		tx.Rollback()
		if e != nil {
			return out, e
		}
		if e = p.Blobs.StoreDocument(ctx, p.db, id, data); e != nil {
			return out, e
		}
	}
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_file", key, input, check, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		if prior {
			return out, authenticator.ErrConflict
		}
		_, e := tx.ExecContext(ctx, `INSERT INTO personnel_file(id,person_id,uploader,request_id,category,object_id,name,content_type,size_bytes,digest)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, id[:], in.Person[:], a.ID[:], in.Request[:], in.Category, dbx.NullableID(in.Object), in.Name, media, len(data), input.Digest)
		if e != nil {
			return out, e
		}
		return operation.Result{ID: id, State: "staged"}, operation.AuditDetails(ctx, tx, a.ID, in.Base, in.Person, uuid.Nil, op, "personnel_file_upload", fileWriteAudit(in, id))
	})
}

func fileWriteAudit(in FileInput, id uuid.UUID) map[string]any {
	meta := map[string]any{"file_id": id, "personnel_request_id": in.Request, "grant_id": in.Grant, "category": in.Category}
	if in.Category == "decision" {
		meta["request_version"] = in.Version
	} else {
		meta["personnel_version"] = in.Version
	}
	return meta
}

type RemoveFile struct {
	FileInput
	ID uuid.UUID `json:"file_id"`
}

func (p *Service) RemoveHRFile(ctx context.Context, a session.Actor, key string, in RemoveFile) (operation.Result, error) {
	audit := beginHRWriteAudit(ctx, a, "personnel_file_remove")
	return p.Operations.RunChecked(ctx, a.ID.String(), "personnel_remove_file", key, in, func(ctx context.Context, tx *sql.Tx) error {
		return checkFileWrite(ctx, tx, a, in.FileInput, &in.ID, audit)
	}, func(ctx context.Context, tx *sql.Tx, op uuid.UUID) (operation.Result, error) {
		res, e := tx.ExecContext(ctx, "DELETE FROM personnel_file WHERE id=? AND uploader=? AND request_id=? AND person_id=? AND category=? AND object_id <=> ? AND NOT bound AND revision IS NULL", in.ID[:], a.ID[:], in.Request[:], in.Person[:], in.Category, dbx.NullableID(in.Object))
		if e != nil {
			return operation.Result{}, e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return operation.Result{}, authenticator.ErrMissing
		}
		// Draft removal does not require the caller's version to match. Record
		// the current version under the personnel lock, not the stale input.
		if in.Category != "decision" {
			if e = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT version FROM personnel_root WHERE person_id=?),0)", in.Person[:]).Scan(&in.Version); e != nil {
				return operation.Result{}, e
			}
		}
		return operation.Result{ID: in.ID, State: "removed"}, operation.AuditDetails(ctx, tx, a.ID, in.Base, in.Person, uuid.Nil, op, "personnel_file_remove", fileWriteAudit(in.FileInput, in.ID))
	})
}

type draftFile struct {
	ID       uuid.UUID `json:"file_id"`
	Request  uuid.UUID `json:"request_id"`
	Category string    `json:"category"`
	Name     string    `json:"name"`
	Object   uuid.UUID `json:"object_id,omitzero"`
}

func (p *Service) otherDraftFiles(ctx context.Context, tx *sql.Tx, a session.Actor, q HRQuery, g HRGrant) (Page[draftFile], error) {
	out := Page[draftFile]{Data: []draftFile{}}
	if g.Role != "editor" || g.Scope.Org != uuid.Nil || !slices.Contains(g.Scope.Fields, "files") || q.Person == uuid.Nil || q.Person == a.ID {
		return out, authenticator.ErrForbidden
	}
	if err := hrTarget(ctx, tx, q.Base, q.Person, false); err != nil {
		return out, err
	}
	scope, anchor, err := p.lookupCursor(a, q)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.request_id,f.category,f.name,f.object_id FROM personnel_file f
 WHERE f.person_id=? AND f.uploader=? AND f.request_id<>? AND NOT f.bound AND f.revision IS NULL AND f.id>?
 AND f.category<>'decision' AND (f.category<>'contract' OR ?)
 AND NOT EXISTS(SELECT 1 FROM personnel_request r WHERE r.id=f.request_id) ORDER BY f.id LIMIT ?`,
		q.Person[:], a.ID[:], q.Request[:], anchor.After[:], slices.Contains(g.Scope.Fields, "contract"), pageSize+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Data) == pageSize {
			out.Next, err = p.sealPageCursor(scope, anchor)
			return out, err
		}
		var f draftFile
		if err = rows.Scan(&f.ID, &f.Request, &f.Category, &f.Name, &f.Object); err != nil {
			return out, err
		}
		out.Data = append(out.Data, f)
		anchor.After = f.ID
	}
	return out, rows.Err()
}
