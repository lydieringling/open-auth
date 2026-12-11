package imageasset

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

var (
	ErrType  = errors.New("UNSUPPORTED_IMAGE_TYPE")
	ErrSize  = errors.New("IMAGE_TOO_LARGE")
	ErrImage = errors.New("INVALID_IMAGE")
	ErrBusy  = errors.New("IMAGE_PROCESSING_BUSY")
)

type Limits struct{ Bytes, Side, Pixels int }

var (
	Logo   = Limits{256 * 1024, 1024, 1024 * 1024}
	Avatar = Limits{1024 * 1024, 4096, 16000000}
	slots  = make(chan struct{}, 2)
)

type Image struct {
	MediaType string `bson:"media_type"`
	Bytes     []byte `bson:"image_bytes"`
	Thumbnail []byte `bson:"thumbnail_jpeg,omitempty" json:"-"`
	Width     int    `bson:"width"`
	Height    int    `bson:"height"`
}

func Normalize(data []byte, media string, limits Limits) (Image, error) {
	if len(data) > limits.Bytes {
		return Image{}, ErrSize
	}
	if media != "image/jpeg" && media != "image/png" {
		return Image{}, ErrType
	}
	info, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) || err == nil && "image/"+format != media {
		return Image{}, ErrType
	}
	if err != nil || info.Width < 1 || info.Height < 1 || info.Width > limits.Side || info.Height > limits.Side || info.Width*info.Height > limits.Pixels {
		return Image{}, ErrImage
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		return Image{}, ErrBusy
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != info.Width || img.Bounds().Dy() != info.Height {
		return Image{}, ErrImage
	}
	buf := imageBuffer{limit: limits.Bytes}
	if format == "jpeg" {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		return Image{}, err
	}
	out := Image{MediaType: media, Bytes: buf.Bytes(), Width: info.Width, Height: info.Height}
	if limits == Avatar {
		out.Thumbnail = thumbnail(img)
	}
	return out, nil
}

const MaxThumbnailBytes = 3 * 1024

// Match the centered object-fit: cover crop of the 28px avatar at up to 2x.
// Run inside the same decode slot so uploads never decode the source twice.
func thumbnail(src image.Image) []byte {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	start := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	size := min(56, side)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.BiLinear.Scale(dst, dst.Bounds(), src, image.Rectangle{Min: start, Max: start.Add(image.Pt(side, side))}, draw.Over, nil)
	for _, quality := range []int{80, 55, 35} {
		buf := imageBuffer{limit: MaxThumbnailBytes}
		if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}) == nil {
			return buf.Bytes()
		}
	}
	return nil
}

type imageBuffer struct {
	bytes.Buffer
	limit int
}

func (b *imageBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, ErrSize
	}
	return b.Buffer.Write(p)
}
