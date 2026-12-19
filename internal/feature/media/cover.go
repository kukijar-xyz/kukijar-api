package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // decoders for image.Decode
	"io"
	"net/http"

	"github.com/oklog/ulid/v2"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	coverWidth   = 400 // px; the largest cover on a page is under 200 px wide
	coverQuality = 85
	maxSide      = 4096 // px; larger pictures are refused before decoding
)

// Cover stores Open Library's cover for a read and returns its path in the bucket. The picture is scaled down
// to coverWidth and re-encoded as JPEG, which drops all metadata.
func (s *Service) Cover(ctx context.Context, actor *auth.Actor, r io.Reader) (string, error) {
	if actor == nil {
		return "", apperr.ErrForbidden
	}
	if _, err := s.users.Get(ctx, actor.UserID); errors.Is(err, apperr.ErrNotFound) {
		return "", apperr.ErrForbidden
	} else if err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxBytes {
		return "", apperr.Invalid("cover", "That image is over 5 MB. Try a smaller one.")
	}
	src, err := decode("cover", data)
	if err != nil {
		return "", err
	}
	b := src.Bounds()
	if b.Dx() > coverWidth {
		out := image.NewRGBA(image.Rect(0, 0, coverWidth, b.Dy()*coverWidth/b.Dx()))
		draw.CatmullRom.Scale(out, out.Bounds(), src, b, draw.Src, nil)
		src = out
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: coverQuality}); err != nil {
		return "", err
	}
	path := "covers/" + ulid.Make().String() + ".jpg"
	_, err = s.store.Put(ctx, path, "image/jpeg", &buf)
	return path, err
}

// decode reads a JPEG, PNG or WebP of at most maxSide a side; errors name field.
// shortcut: EXIF orientation is ignored, so some phone JPEGs come out sideways; read the tag if people hit it.
func decode(field string, data []byte) (image.Image, error) {
	bad := apperr.Invalid(field, "That file type isn’t supported. Use a JPEG, PNG or WebP image.")
	ct := http.DetectContentType(data)
	var cfg image.Config
	var err error
	switch ct {
	case "image/jpeg", "image/png":
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	default:
		return nil, bad
	}
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return nil, apperr.Invalid(field, "That image file looks damaged")
	}
	if cfg.Width > maxSide || cfg.Height > maxSide {
		return nil, apperr.Invalid(field, "That image is too large; try a smaller one")
	}
	var src image.Image
	if ct == "image/webp" {
		src, err = webp.Decode(bytes.NewReader(data))
	} else {
		src, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, apperr.Invalid(field, "That image file looks damaged")
	}
	return src, nil
}
