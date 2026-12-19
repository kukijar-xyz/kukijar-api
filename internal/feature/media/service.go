// Package media records the images kukijar-web stores in the bucket (kuki pictures, avatars, read covers)
// and deletes the ones no longer used.
package media

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

const maxPixels = 40_000_000 // the largest kuki picture we accept

type Store interface {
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

// AddImage records a kuki picture that kukijar-web already cleaned and stored at path, under the actor's folder.
func (s *Service) AddImage(ctx context.Context, actor *auth.Actor, path string, width, height int) (*Image, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	if _, err := s.users.Get(ctx, actor.UserID); errors.Is(err, apperr.ErrNotFound) {
		return nil, apperr.ErrForbidden
	} else if err != nil {
		return nil, err
	}
	if err := CheckPath("path", actor.UserID+"/", path); err != nil {
		return nil, err
	}
	if width <= 0 || height <= 0 || width*height > maxPixels {
		return nil, apperr.Invalid("width", "Give the image’s real width and height")
	}
	id := ulid.Make().String()
	err := s.q.InsertImage(ctx, InsertImageParams{ID: id, OwnerID: actor.UserID, StoragePath: path,
		Width: int32(width), Height: int32(height)})
	return &Image{ID: id, URL: storage.PublicPrefix + path, Width: width, Height: height}, err
}

// CheckPath refuses a bucket path from kukijar-web that is not inside prefix, the actor's own folder.
// ".." is refused too, so a path can't reach another folder that we later delete from.
func CheckPath(field, prefix, path string) error {
	if !strings.HasPrefix(path, prefix) || len(path) == len(prefix) || strings.Contains(path, "..") {
		return apperr.Invalid(field, "That image path isn’t valid. Upload the image again.")
	}
	return nil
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
