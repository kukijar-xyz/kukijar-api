// Package saves holds private bookmarks. Nobody else ever sees what someone saved.
package saves

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	users *users.Service
}

func NewService(pool *pgxpool.Pool, u *users.Service) *Service {
	return &Service{pool: pool, q: New(pool), users: u}
}

// Set saves or unsaves a post for the actor.
func (s *Service) Set(ctx context.Context, actor *auth.Actor, postID string, on bool) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if !on {
		return s.q.Unsave(ctx, UnsaveParams{UserID: actor.UserID, PostID: postID})
	}
	var author string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		author, err = q.PostAuthor(ctx, postID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if err := q.Save(ctx, SaveParams{UserID: actor.UserID, PostID: postID}); err != nil {
			return err
		}
		_, err = s.users.MaybeEndProbation(ctx, tx, author) // a save counts like a good reaction
		return err
	})
	if err == nil {
		analytics.Capture(actor.UserID, "kuki_saved", analytics.Props{"kuki_id": postID, "author_id": author})
	}
	return err
}

// Among reports which of the posts the actor has saved.
func (s *Service) Among(ctx context.Context, actor *auth.Actor, postIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if actor == nil || len(postIDs) == 0 {
		return out, nil
	}
	ids, err := s.q.SavedAmong(ctx, SavedAmongParams{UserID: actor.UserID, PostIds: postIDs})
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
