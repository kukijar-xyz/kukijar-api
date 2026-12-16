// Package feed builds a reader's home feed: newest first, only from tracks they follow.
package feed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const pageSize = 20

// feedPageSize is smaller: the web feed loads the next page as the reader scrolls.
const feedPageSize = 10

type Service struct{ q *Queries }

func NewService(pool *pgxpool.Pool) *Service { return &Service{q: New(pool)} }

type Item struct {
	Post       Post
	Author     User
	TrackTitle string
	TrackSlug  string
	FirstHTML  string
	SavedAt    time.Time // Saved list only
}

// Page returns one page of the actor's feed, optionally only one track. next is "" on the last page.
func (s *Service) Page(ctx context.Context, actor *auth.Actor, trackID, cursor string) (items []Item, next string, err error) {
	if actor == nil {
		return nil, "", apperr.ErrForbidden
	}
	at, id := time.Now().Add(time.Hour), "~"
	if cursor != "" {
		if at, id, err = posts.DecodeCursor(cursor); err != nil {
			return nil, "", apperr.Invalid("cursor", "Bad page link")
		}
	}
	rows, err := s.q.Feed(ctx, FeedParams{FollowerID: actor.UserID, TrackID: trackID, BeforeAt: at, BeforeID: id, Lim: feedPageSize})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		items = append(items, Item{Post: r.Post, Author: r.User, TrackTitle: r.TrackTitle, TrackSlug: r.TrackSlug, FirstHTML: r.BodyHtml})
	}
	if len(rows) == feedPageSize {
		last := rows[len(rows)-1].Post
		next = posts.EncodeCursor(last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// Public is the signed-out home: everyone's newest posts, optionally one topic (by slug).
func (s *Service) Public(ctx context.Context, topic, cursor string) (items []Item, next string, err error) {
	at, id := time.Now().Add(time.Hour), "~"
	if cursor != "" {
		if at, id, err = posts.DecodeCursor(cursor); err != nil {
			return nil, "", apperr.Invalid("cursor", "Bad page link")
		}
	}
	rows, err := s.q.Public(ctx, PublicParams{Topic: topic, BeforeAt: at, BeforeID: id, Lim: pageSize})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		items = append(items, Item{Post: r.Post, Author: r.User, TrackTitle: r.TrackTitle, TrackSlug: r.TrackSlug, FirstHTML: r.BodyHtml})
	}
	if len(rows) == pageSize {
		last := rows[len(rows)-1].Post
		next = posts.EncodeCursor(last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// Saved lists the actor's bookmarks, most recently saved first.
func (s *Service) Saved(ctx context.Context, actor *auth.Actor, cursor string) (items []Item, next string, err error) {
	if actor == nil {
		return nil, "", apperr.ErrForbidden
	}
	at, id := time.Now().Add(time.Hour), "~"
	if cursor != "" {
		if at, id, err = posts.DecodeCursor(cursor); err != nil {
			return nil, "", apperr.Invalid("cursor", "Bad page link")
		}
	}
	rows, err := s.q.Saved(ctx, SavedParams{UserID: actor.UserID, BeforeAt: at, BeforeID: id, Lim: pageSize})
	if err != nil {
		return nil, "", err
	}
	for _, r := range rows {
		items = append(items, Item{Post: r.Post, Author: r.User, TrackTitle: r.TrackTitle, TrackSlug: r.TrackSlug, FirstHTML: r.BodyHtml, SavedAt: r.SavedAt})
	}
	if len(rows) == pageSize {
		last := rows[len(rows)-1]
		next = posts.EncodeCursor(last.SavedAt, last.Post.ID)
	}
	return items, next, nil
}
