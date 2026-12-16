package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // decoders for image.Decode
	"io"
	"log/slog"
	"net/http"

	"github.com/oklog/ulid/v2"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	avatarSize    = 400  // px, square
	maxAvatarSide = 4096 // px; larger photos are refused before decoding
	avatarsPerDay = 10
	avatarQuality = 85
)

// Avatar stores a profile photo for any signed-in member and sets it on their profile.
// The image is cropped to a centered square and re-encoded as JPEG, which drops all metadata.
// It returns the photo's path in the bucket.
func (s *Service) Avatar(ctx context.Context, actor *auth.Actor, r io.Reader) (string, error) {
	if actor == nil {
		return "", apperr.ErrForbidden
	}
	if _, err := s.users.Get(ctx, actor.UserID); errors.Is(err, apperr.ErrNotFound) {
		return "", apperr.ErrForbidden
	} else if err != nil {
		return "", err
	}
	if n, err := s.q.CountAvatarUploads(ctx, actor.UserID); err != nil {
		return "", err
	} else if n >= avatarsPerDay {
		return "", apperr.Invalid("photo", "You’ve changed your photo a lot today. Try again tomorrow.")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxBytes {
		return "", apperr.Invalid("photo", "That image is over 5 MB. Try a smaller one.")
	}
	sq, err := squareAvatar(data)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, sq, &jpeg.Options{Quality: avatarQuality}); err != nil {
		return "", err
	}
	path := "avatars/" + actor.UserID + "/" + ulid.Make().String() + ".jpg"
	if _, err := s.store.Put(ctx, path, "image/jpeg", &buf); err != nil {
		return "", err
	}
	if err := s.q.InsertAvatarUpload(ctx, actor.UserID); err != nil {
		return "", err
	}
	return path, s.replaceAvatar(ctx, actor, &path)
}

// RemoveAvatar puts the actor back on initials and deletes the stored photo.
func (s *Service) RemoveAvatar(ctx context.Context, actor *auth.Actor) error {
	return s.replaceAvatar(ctx, actor, nil)
}

func (s *Service) replaceAvatar(ctx context.Context, actor *auth.Actor, path *string) error {
	prev, err := s.users.SetAvatar(ctx, actor, path)
	if err != nil || prev == nil || *prev == "" {
		return err
	}
	if err := s.store.Delete(ctx, *prev); err != nil {
		slog.Warn("delete old avatar", "err", err, "path", *prev) // best effort: the profile already changed
	}
	return nil
}

// squareAvatar decodes a JPEG, PNG or WebP and returns its centered square, scaled to avatarSize.
func squareAvatar(data []byte) (image.Image, error) {
	src, err := decode("photo", data)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	out := image.NewRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	draw.CatmullRom.Scale(out, out.Bounds(), src, crop, draw.Src, nil)
	return out, nil
}

// decode reads a JPEG, PNG or WebP of at most maxAvatarSide a side; errors name field.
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
	if cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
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
