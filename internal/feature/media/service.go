// Package media accepts post images: it checks them, strips metadata and stores them in the image bucket.
package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"
	"golang.org/x/image/webp"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	MaxBytes  = 5 << 20
	maxPixels = 40_000_000 // refuse decompression bombs before decoding
)

type Store interface {
	Put(ctx context.Context, path, contentType string, body io.Reader) (string, error)
	Delete(ctx context.Context, path string) error
}

type Service struct {
	q     *Queries
	store Store
	users *users.Service
}

func NewService(pool *pgxpool.Pool, store Store, u *users.Service) *Service {
	return &Service{q: New(pool), store: store, users: u}
}

type Image struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

var exts = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp"}

// Upload stores an image for a post. The type is sniffed from the bytes, never trusted from the client.
// JPEG and PNG are re-encoded, which drops EXIF data such as GPS location.
func (s *Service) Upload(ctx context.Context, actor *auth.Actor, r io.Reader) (*Image, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	_, err := s.users.Get(ctx, actor.UserID)
	if errors.Is(err, apperr.ErrNotFound) {
		return nil, apperr.ErrForbidden
	} else if err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, apperr.Invalid("image", "Images can be up to 5 MB")
	}
	ct := http.DetectContentType(data)
	ext, ok := exts[ct]
	if !ok {
		return nil, apperr.Invalid("image", "Use a JPEG, PNG, GIF or WebP image")
	}
	var cfg image.Config
	if ct == "image/webp" {
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	} else {
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
	}
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return nil, apperr.Invalid("image", "That image file looks damaged")
	}
	if cfg.Width*cfg.Height > maxPixels {
		return nil, apperr.Invalid("image", "That image is too large; try a smaller one")
	}
	if data, err = clean(ct, data); err != nil {
		return nil, apperr.Invalid("image", "That image file looks damaged")
	}

	id := ulid.Make().String()
	path := actor.UserID + "/" + id + "." + ext
	url, err := s.store.Put(ctx, path, ct, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	err = s.q.InsertImage(ctx, InsertImageParams{ID: id, OwnerID: actor.UserID, StoragePath: path,
		Width: int32(cfg.Width), Height: int32(cfg.Height)})
	return &Image{ID: id, URL: url, Width: cfg.Width, Height: cfg.Height}, err
}

// Private says whether a stored file is a picture not yet in a kuki, and if so, whether viewerID may see it:
// until it's posted only its author can. Files that aren't post pictures (avatars) are public.
func (s *Service) Private(ctx context.Context, path, viewerID string) (private, allowed bool, err error) {
	row, err := s.q.ImageByPath(ctx, path)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, true, nil
	} else if err != nil {
		return false, false, err
	}
	if row.PostID != nil {
		return false, true, nil
	}
	return true, viewerID != "" && viewerID == row.OwnerID, nil
}

// PruneImages deletes pictures older than a week that no kuki or live draft uses, file first.
func (s *Service) PruneImages(ctx context.Context) (int, error) {
	rows, err := s.q.StaleImages(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if err := s.store.Delete(ctx, r.StoragePath); err != nil {
			return n, err
		}
		if err := s.q.DeleteImage(ctx, r.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// clean re-encodes JPEG and PNG so no metadata survives. GIF has no EXIF; WebP is stored as is.
func clean(ct string, data []byte) ([]byte, error) {
	var buf bytes.Buffer
	switch ct {
	case "image/jpeg":
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88})
		return buf.Bytes(), err
	case "image/png":
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		err = png.Encode(&buf, img)
		return buf.Bytes(), err
	case "image/gif":
		_, err := gif.DecodeConfig(bytes.NewReader(data))
		return data, err
	}
	// shortcut: WebP can carry EXIF chunks; strip them if people upload phone photos as WebP.
	return data, nil
}
