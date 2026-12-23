package platform

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/google/uuid"
)

func TestPersonnelFileSetLimit(t *testing.T) {
	files := make([]uuid.UUID, maxRequestFiles+1)
	for i := range files {
		files[i] = uuid.New()
	}
	for _, fixture := range []struct {
		name               string
		proposal, decision []uuid.UUID
		want               bool
	}{
		{"19+1", files[:19], files[19:20], true},
		{"20+0", files[:20], nil, true},
		{"20+1", files[:20], files[20:], false},
		{"duplicate", files[:1], files[:1], false},
		{"missing ID", nil, []uuid.UUID{uuid.Nil}, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			if got := validFileSet(fixture.proposal, fixture.decision); got != fixture.want {
				t.Fatalf("validFileSet=%t, want %t", got, fixture.want)
			}
		})
	}
}

func TestPersonnelFileContainers(t *testing.T) {
	var jpg, pic bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	doc := func(body string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for path, raw := range map[string]string{
			"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
			"word/document.xml":   body,
		} {
			w, e := z.Create(path)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write([]byte(raw)); e != nil {
				t.Fatal(e)
			}
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	prefix := "%PDF-1.4\n1 0 obj\n<</Type /Catalog>>\nendobj\n"
	pdf := []byte(prefix + fmt.Sprintf("xref\n0 2\n0000000000 65535 f \n0000000009 00000 n \ntrailer\n<</Size 2 /Root 1 0 R>>\nstartxref\n%d\n%%%%EOF", len(prefix)))
	for _, v := range []struct {
		name string
		b    []byte
		ok   bool
	}{
		{"a.PDF", pdf, true}, {"b.jpeg", jpg.Bytes(), true}, {"c.png", pic.Bytes(), true},
		{"d.docx", doc(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body/></w:document>`), true},
		{"fake.docx", doc("<w:document>"), false}, {"fake.pdf", []byte("%PDF-1.4 1 0 obj endobj startxref 0 %%EOF"), false},
		{"fake.png", jpg.Bytes(), false}, {"fake.jpg", pic.Bytes(), false}, {"../a.pdf", pdf, false}, {"empty.pdf", nil, false},
		{"truncated.png", pic.Bytes()[:32], false}, {"oversize.jpg", append(jpg.Bytes(), make([]byte, MaxFile)...), false},
	} {
		if (fileType(v.name, v.b) != "") != v.ok {
			t.Error(v.name)
		}
	}
}
