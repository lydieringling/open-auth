package imageasset

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"
)

func TestAvatarThumbnail(t *testing.T) {
	// Colored edges should be cropped out, transparent areas should become white.
	img := image.NewNRGBA(image.Rect(0, 0, 360, 120))
	for y := range 120 {
		for x := range 360 {
			if x < 120 || x >= 240 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			} else if x >= 180 {
				img.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	avatar, err := Normalize(raw.Bytes(), "image/png", Avatar)
	if err != nil {
		t.Fatal(err)
	}
	logo, err := Normalize(raw.Bytes(), "image/png", Logo)
	if err != nil || len(logo.Thumbnail) != 0 || !bytes.Equal(avatar.Bytes, logo.Bytes) {
		t.Fatalf("unexpected change to logo or original encoding: %v", err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(avatar.Thumbnail))
	if err != nil || decoded.Bounds() != image.Rect(0, 0, 56, 56) {
		t.Fatalf("invalid thumbnail: %v", err)
	}
	r, g, b, _ := decoded.At(5, 28).RGBA()
	if min(r, g, b) < 60000 {
		t.Fatal("expected white background")
	}
	r, g, b, _ = decoded.At(50, 28).RGBA()
	if max(r, g) > 5000 || b < 60000 {
		t.Fatal("expected blue right half of the center crop")
	}
}

func TestNoisyThumbnailBudget(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 56, 56))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(rng.Uint32())
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	data := thumbnail(img)
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil || len(data) > MaxThumbnailBytes {
		t.Fatalf("thumbnail size %d, decode error %v", len(data), err)
	}
}
