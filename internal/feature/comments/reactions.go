package comments

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

// React sets the viewer's one reaction on a live comment. Only the 5 good kinds: comments have no Slop,
// and their reactions change no trust and send no notification.
func (s *Service) React(ctx context.Context, actor *auth.Actor, id, kind string) (reactions.Summary, error) {
	if k, ok := reactions.KindByID(kind); !ok || k.ID == "slop" {
		return reactions.Summary{}, apperr.Invalid("kind", "Pick one of the 5 reactions")
	}
	return s.setReaction(ctx, actor, id, func(q *Queries) error {
		return q.UpsertReaction(ctx, UpsertReactionParams{UserID: actor.UserID, CommentID: id, Kind: kind})
	})
}

// Unreact takes the viewer's reaction back; having none is fine.
func (s *Service) Unreact(ctx context.Context, actor *auth.Actor, id string) (reactions.Summary, error) {
	return s.setReaction(ctx, actor, id, func(q *Queries) error {
		return q.DeleteReaction(ctx, DeleteReactionParams{UserID: actor.UserID, CommentID: id})
	})
}

func (s *Service) setReaction(ctx context.Context, actor *auth.Actor, id string, change func(*Queries) error) (reactions.Summary, error) {
	if actor == nil {
		return reactions.Summary{}, apperr.ErrForbidden
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		w, err := q.CommentForWrite(ctx, id) // locks it, so a delete can't leave a reaction on a placeholder
		if err != nil {
			return notFound(err)
		}
		if w.State != "live" {
			return apperr.ErrNotFound
		}
		return change(q)
	})
	if err != nil {
		return reactions.Summary{}, err
	}
	sums, err := s.summaries(ctx, actor, []string{id})
	return sums[id], err
}

// summaries are the reaction footers of the comments, with the viewer's own kind. Every person counts the same.
func (s *Service) summaries(ctx context.Context, viewer *auth.Actor, ids []string) (map[string]reactions.Summary, error) {
	rows, err := s.q.ReactionCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	counts := map[string]map[string]float32{}
	for _, r := range rows {
		if counts[r.CommentID] == nil {
			counts[r.CommentID] = map[string]float32{}
		}
		counts[r.CommentID][r.Kind] = float32(r.N)
	}
	out := map[string]reactions.Summary{}
	for id, w := range counts {
		out[id] = reactions.Summarize(w)
	}
	if viewer == nil {
		return out, nil
	}
	mine, err := s.q.MyReactions(ctx, MyReactionsParams{UserID: viewer.UserID, Ids: ids})
	if err != nil {
		return nil, err
	}
	for _, m := range mine {
		k, _ := reactions.KindByID(m.Kind)
		sum := out[m.CommentID]
		sum.Mine = &k
		out[m.CommentID] = sum
	}
	return out, nil
}
