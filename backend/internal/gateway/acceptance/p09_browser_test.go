package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/profile"
	"open-auth/internal/gateway/webui"
)

func TestP09Browser(t *testing.T) {
	if os.Getenv("OPEN_AUTH_P09_BROWSER") != "1" {
		t.Skip("enable the P09 browser matrix")
	}
	f := newM3Fixture(t)
	s := f.s
	member := consolePerson(t, f, f.owner.Base, "P09 合成成员")
	manager := consolePerson(t, f, f.owner.Base, "P09 合成组织管理员")
	department := p06Organization(t, f, f.owner.Base, manager.id, "department", "P09 合成研发部")
	p06Organization(t, f, f.owner.Base, f.owner.ID, "department", "P09 合成运营部")
	cross := p08CrossBase(t, f)
	f.register(t, "p09-fixture")

	frontend, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "web", "frontend"))
	if err != nil {
		t.Fatal(err)
	}
	dist := os.Getenv("OPEN_AUTH_P09_DIST")
	if dist == "" {
		dist = filepath.Join(frontend, "dist")
	}
	s.pages, err = webui.Open(dist)
	if err != nil {
		t.Fatalf("build the frontend before P09 browser acceptance: %v", err)
	}
	thumbnail := os.Getenv("OPEN_AUTH_MONGO_URI") != "" && os.Getenv("OPEN_AUTH_P09_BASELINE") != "1" && os.Getenv("OPEN_AUTH_P09_MIXED") == ""
	if thumbnail {
		s.avatars = profile.NewAvatars(avatarMongo(t, s.db))
	}
	s.rebuild(t)
	if thumbnail {
		var view profile.View
		requestJSON(t, member.browser, s.origin, "GET", "/v1/profile", "", nil, &view, 200)
		// Opaque, non-square test image makes the overview crop visible in screenshots.
		img := image.NewRGBA(image.Rect(0, 0, 240, 180))
		for y := range 180 {
			for x := range 240 {
				pixel := color.RGBA{R: 100, G: uint8(148 + y/2), B: 235, A: 255}
				if (x-148)*(x-148)+(y-61)*(y-61) < 25*25 {
					pixel = color.RGBA{R: 255, G: 225, B: 160, A: 255}
				}
				if y > 90+(x-85)*(x-85)/120 {
					pixel = color.RGBA{R: 47, G: 140, B: 143, A: 255}
				}
				if y > 115+(x-170)*(x-170)/180 {
					pixel = color.RGBA{R: 40, G: 91, B: 128, A: 255}
				}
				img.SetRGBA(x, y, pixel)
			}
		}
		var photo bytes.Buffer
		if err := png.Encode(&photo, img); err != nil {
			t.Fatal(err)
		}
		assertStatus(t, resourceRequest(t, member.browser, s.origin, "PUT", "/v1/profile/avatar", "",
			fmt.Sprintf(`"%d"`, view.Version), uuid.NewString(), "image/png", photo.Bytes()), 200)
	}
	var oldest uuid.UUID
	if os.Getenv("OPEN_AUTH_P09_BASELINE") != "1" && os.Getenv("OPEN_AUTH_P09_MIXED") == "" {
		oldest = seedPersonalRequests(t, f, member)
	}
	input, err := json.Marshal(map[string]any{
		"oldest": oldest,
		"origin": s.origin, "department": department.String(), "thumbnail": thumbnail,
		"member": member, "manager": manager, "cross": cross,
		"multi":  consoleIdentity{Login: f.login, Password: f.password},
		"system": consoleIdentity{Login: "acceptance-admin", Password: f.adminPassword},
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := os.Getenv("OPEN_AUTH_P09_RUNNER")
	if runner == "" {
		runner = filepath.Join(frontend, "scripts", "p09-console.mjs")
	}
	cmd := exec.CommandContext(t.Context(), "node", runner)
	cmd.Stdin, cmd.Dir = bytes.NewReader(input), frontend
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("P09 browser acceptance: %v\n%s", err, output)
	}
	t.Log(string(output))
}

func seedPersonalRequests(t *testing.T, f m3Fixture, member consoleIdentity) uuid.UUID {
	t.Helper()
	id := uuid.New()
	sqlExec(t, f.s.db, `INSERT INTO approval_request (id,kind,initiator_id,subject_id,target_org_id,state,created_at,expires_at)
        VALUES (?,'join',?,?,?,'pending',UTC_TIMESTAMP(6)-INTERVAL 2 DAY,UTC_TIMESTAMP(6)+INTERVAL 1 DAY)`, id[:], member.id[:], member.id[:], f.owner.Base[:])
	sqlExec(t, f.s.db, `INSERT INTO approval_step (request_id,side,org_id) VALUES (?,'target',?)`, id[:], f.owner.Base[:])
	sqlExec(t, f.s.db, `INSERT INTO approval_request (id,kind,initiator_id,subject_id,target_org_id,state,created_at,expires_at,resolved_at,resolution_code)
        WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<150)
        SELECT UUID_TO_BIN(UUID()),'join',?,?,?,'withdrawn',UTC_TIMESTAMP(6)-INTERVAL 1 DAY,UTC_TIMESTAMP(6)+INTERVAL 1 DAY,UTC_TIMESTAMP(6),'withdrawn' FROM n`, member.id[:], member.id[:], f.owner.Base[:])
	return id
}
