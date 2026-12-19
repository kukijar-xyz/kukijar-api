package media

import (
	"context"
	"errors"
	"log/slog"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const avatarsPerDay = 10

// SetAvatar sets a profile photo that kukijar-web already cropped and stored at path, under avatars/{userID}/.
func (s *Service) SetAvatar(ctx context.Context, actor *auth.Actor, path string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if _, err := s.users.Get(ctx, actor.UserID); errors.Is(err, apperr.ErrNotFound) {
		return apperr.ErrForbidden
	} else if err != nil {
		return err
	}
	if err := CheckPath("path", "avatars/"+actor.UserID+"/", path); err != nil {
		return err
	}
	if n, err := s.q.CountAvatarUploads(ctx, actor.UserID); err != nil {
		return err
	} else if n >= avatarsPerDay {
		return apperr.Invalid("photo", "You’ve changed your photo a lot today. Try again tomorrow.")
	}
	if err := s.q.InsertAvatarUpload(ctx, actor.UserID); err != nil {
		return err
	}
	return s.replaceAvatar(ctx, actor, &path)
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
