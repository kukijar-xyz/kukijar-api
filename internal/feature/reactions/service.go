// Package reactions holds one reaction per reader per post, weighted by the reader's trust.
// Counts never leave this package: callers get the top emojis and a "Mostly …" line.
package reactions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

type Kind struct {
	ID, Emoji, Label string
}

// Kinds in tray order; Slop is last and set apart in the UI.
var Kinds = []Kind{
	{"sweet", "🍪", "Sweet"},
	{"insight", "💡", "Insightful"},
	{"dope", "🔥", "Dope"},
	{"curious", "👀", "Interesting"},
	{"learned", "🧠", "Learned this"},
	{"slop", "🗑️", "Slop"},
}

func KindByID(id string) (Kind, bool) {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == id })
	if i < 0 {
		return Kind{}, false
	}
	return Kinds[i], true
}

// Folding: weighted Slop above half the total, once the total weight is at least 3, from at least 2 people.
const (
	foldShare         = 0.5
	foldMinWeight     = 3
	foldMinSlopPeople = 2
)

type Service struct {
	pool  *pgxpool.Pool
	q     *Queries
	users *users.Service
}

func NewService(pool *pgxpool.Pool, u *users.Service) *Service {
	return &Service{pool: pool, q: New(pool), users: u}
}

// React sets the actor's reaction. Slop needs a reason, which only the author and moderators see.
func (s *Service) React(ctx context.Context, actor *auth.Actor, postID, kind, reason string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if _, ok := KindByID(kind); !ok {
		return apperr.Invalid("kind", "Pick one of the reactions")
	}
	var slopReason *string
	if kind == "slop" {
		reason = strings.TrimSpace(reason)
		if n := utf8.RuneCountInString(reason); n < 5 || n > 280 {
			return apperr.Invalid("reason", "Say in a few words why this is slop")
		}
		slopReason = &reason
	}
	var author string
	var trust float32
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		author, err = q.PostAuthor(ctx, postID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if author == actor.UserID {
			return apperr.Invalid("kind", "You can’t react to your own kuki")
		}
		trust, err = q.Trust(ctx, actor.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrForbidden
		} else if err != nil {
			return err
		}
		if err := q.Upsert(ctx, UpsertParams{UserID: actor.UserID, PostID: postID, Kind: kind, SlopReason: slopReason, Weight: trust}); err != nil {
			return err
		}
		e := notifications.Event{Kind: notifications.Reaction, Recipient: author, Actor: actor.UserID, PostID: postID}
		if kind == "slop" {
			e = notifications.Event{Kind: notifications.Slop, Recipient: author, PostID: postID, Reason: reason}
		}
		if err := notifications.Notify(ctx, tx, e); err != nil {
			return err
		}
		if err := refold(ctx, tx, q, postID, author); err != nil {
			return err
		}
		_, err = s.users.MaybeEndProbation(ctx, tx, author)
		return err
	})
	if err == nil {
		_, level := users.TrustLevel(trust)
		props := analytics.Props{"kuki_id": postID, "kind": kind, "author_id": author, "reactor_trust_bucket": level}
		analytics.Capture(actor.UserID, "reaction_added", props)
		if kind == "slop" {
			analytics.Capture(actor.UserID, "slop_flagged", props)
		}
	}
	return err
}

// Remove takes the actor's reaction back.
func (s *Service) Remove(ctx context.Context, actor *auth.Actor, postID string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.Delete(ctx, DeleteParams{UserID: actor.UserID, PostID: postID}); err != nil {
			return err
		}
		// taking back a Slop can unfold the kuki, which can end its author's probation
		author, err := q.PostAuthor(ctx, postID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if err := refold(ctx, tx, q, postID, author); err != nil {
			return err
		}
		_, err = s.users.MaybeEndProbation(ctx, tx, author)
		return err
	})
	if err == nil {
		analytics.Capture(actor.UserID, "reaction_removed", analytics.Props{"kuki_id": postID})
	}
	return err
}

// refold folds or unfolds the post, and tells its author the first time it folds.
func refold(ctx context.Context, tx pgx.Tx, q *Queries, postID, author string) error {
	rows, err := q.Weights(ctx, []string{postID})
	if err != nil {
		return err
	}
	var total, slop float32
	var slopPeople int32
	for _, r := range rows {
		total += r.Weight
