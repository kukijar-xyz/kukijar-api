// Package sharecard draws the image LinkedIn, X and others show when someone shares a post.
// Cards are cached in storage under a key that changes when the post or its author's profile does.
package sharecard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

type Store interface {
	Get(ctx context.Context, path string) ([]byte, error)
	Put(ctx context.Context, path, contentType string, body io.Reader) (string, error)
}

type Service struct {
	q     *Queries
	store Store
}

func NewService(pool *pgxpool.Pool, store Store) *Service {
	return &Service{q: New(pool), store: store}
}

// Version changes whenever a post's card would look different; put it in card URLs so sites refetch.
func Version(postUpdated, profileUpdated time.Time) string {
	return fmt.Sprintf("k%d-%d", postUpdated.Unix(), profileUpdated.Unix()) // "k": title and @handle, redraws older cards
}

// PNG returns a post's share card, drawing and caching it on first use.
// shortcut: cards for old versions stay in storage; prune cards/ if storage use matters.
func (s *Service) PNG(ctx context.Context, postID string) ([]byte, error) {
	d, err := s.q.CardData(ctx, postID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	path := "cards/" + d.ID + "-" + Version(d.UpdatedAt, d.ProfileUpdatedAt) + ".png"
	if b, err := s.store.Get(ctx, path); err == nil {
		return b, nil
	}
	c := card{Track: d.TrackTitle, Number: int(d.Number), Title: d.Title, Text: markdown.Excerpt(d.BodyHtml, 220), Handle: d.Handle, Color: d.Color}
	png, err := render(c)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Put(ctx, path, "image/png", bytes.NewReader(png)); err != nil {
		slog.Warn("cache share card", "err", err, "post", postID) // still serve it
	}
	return png, nil
}
