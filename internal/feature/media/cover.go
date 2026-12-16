package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"

	"github.com/oklog/ulid/v2"
	"golang.org/x/image/draw"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const coverWidth = 400 // px; the largest cover on a page is under 200 px wide

// Cover stores a book cover for a read and returns its path in the bucket. The picture is scaled down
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
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: avatarQuality}); err != nil {
		return "", err
	}
	path := "covers/" + ulid.Make().String() + ".jpg"
	_, err = s.store.Put(ctx, path, "image/jpeg", &buf)
	return path, err
}
