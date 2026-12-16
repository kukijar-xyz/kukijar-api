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
		if r.Kind == "slop" {
			slop, slopPeople = r.Weight, r.People
		}
	}
	folded := total >= foldMinWeight && slop > foldShare*total && slopPeople >= foldMinSlopPeople
	n, err := q.SetFolded(ctx, SetFoldedParams{ID: postID, Folded: folded})
	if err != nil || n == 0 || !folded {
		return err
	}
	return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.Folded, Recipient: author, PostID: postID})
}

// Reason is one reader's word on why a post is slop. Who sent it never leaves this package.
type Reason struct {
	Text string
	At   time.Time
}

// SlopReasons are for the post's author only (moderators come later).
func (s *Service) SlopReasons(ctx context.Context, actor *auth.Actor, postID string) ([]Reason, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	author, err := s.q.PostAuthor(ctx, postID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if author != actor.UserID {
		return nil, apperr.ErrForbidden
	}
	rows, err := s.q.SlopReasons(ctx, postID)
	out := make([]Reason, 0, len(rows))
	for _, r := range rows {
		if r.SlopReason != nil {
			out = append(out, Reason{Text: *r.SlopReason, At: r.CreatedAt})
		}
	}
	return out, err
}

// SlopGroup is one of the actor's kukis with every Slop reason on it.
type SlopGroup struct {
	PostID, PostSlug, PostHTML, Track string
	Folded                            bool
	PostedAt                          time.Time
	Reasons                           []Reason
}

// MySlopReasons lists Slop reasons on all of the actor's kukis, newest kuki first.
func (s *Service) MySlopReasons(ctx context.Context, actor *auth.Actor) ([]SlopGroup, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	rows, err := s.q.AuthorSlopReasons(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}
	var out []SlopGroup
	for _, r := range rows {
		if r.SlopReason == nil {
			continue
		}
		if len(out) == 0 || out[len(out)-1].PostID != r.PostID {
			out = append(out, SlopGroup{PostID: r.PostID, PostSlug: r.PostSlug, PostHTML: r.PostHtml, Track: r.TrackTitle, Folded: r.Folded, PostedAt: r.PostedAt})
		}
		g := &out[len(out)-1]
		g.Reasons = append(g.Reasons, Reason{Text: *r.SlopReason, At: r.CreatedAt})
	}
	return out, nil
}

// Summary is what readers see under a post. It has no numbers by design.
type Summary struct {
	Top  []Kind // up to 3, heaviest first, never Slop
	Text string // "Mostly sweet"; empty when there are no reactions
	Mine *Kind  // the viewer's own reaction
}

// Summaries returns a summary per post ID (missing posts get the zero Summary).
func (s *Service) Summaries(ctx context.Context, actor *auth.Actor, postIDs []string) (map[string]Summary, error) {
	out := make(map[string]Summary, len(postIDs))
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := s.q.Weights(ctx, postIDs)
	if err != nil {
		return nil, err
	}
	weights := map[string]map[string]float32{}
	for _, r := range rows {
		if r.Kind == "slop" {
			continue
		}
		if weights[r.PostID] == nil {
			weights[r.PostID] = map[string]float32{}
		}
		weights[r.PostID][r.Kind] = r.Weight
	}
	for id, w := range weights {
		out[id] = summarize(w)
	}
	if actor != nil {
		mine, err := s.q.Mine(ctx, MineParams{UserID: actor.UserID, PostIds: postIDs})
		if err != nil {
			return nil, err
		}
		for _, m := range mine {
			k, _ := KindByID(m.Kind)
			sum := out[m.PostID]
			sum.Mine = &k
			out[m.PostID] = sum
		}
	}
	return out, nil
}

func summarize(w map[string]float32) Summary {
	var kinds []Kind
	for _, k := range Kinds {
		if w[k.ID] > 0 {
			kinds = append(kinds, k)
		}
	}
	slices.SortStableFunc(kinds, func(a, b Kind) int { // heaviest first; ties keep tray order
		switch {
		case w[a.ID] > w[b.ID]:
			return -1
		case w[a.ID] < w[b.ID]:
			return 1
		}
		return 0
	})
	if len(kinds) > 3 {
		kinds = kinds[:3]
	}
	var sum Summary
	if len(kinds) > 0 {
		sum.Top, sum.Text = kinds, "Mostly "+strings.ToLower(kinds[0].Label)
	}
	return sum
}

// Reactors is the author's private "who reacted" list. Counts are fine here: only the author sees them.
type Reactors struct {
	Counts map[string]int // per kind, Slop included
	Total  int            // every positive reaction
	People []ReactorsRow  // newest first, never Slop
}

// WhoReacted is for the post's author only.
func (s *Service) WhoReacted(ctx context.Context, actor *auth.Actor, postID string, limit int) (Reactors, error) {
	var out Reactors
	if actor == nil {
		return out, apperr.ErrForbidden
	}
	author, err := s.q.PostAuthor(ctx, postID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperr.ErrNotFound
	} else if err != nil {
		return out, err
	}
	if author != actor.UserID {
		return out, apperr.ErrForbidden
	}
	counts, err := s.q.CountKinds(ctx, postID)
	if err != nil {
		return out, err
	}
	out.Counts = make(map[string]int, len(counts))
	for _, c := range counts {
		out.Counts[c.Kind] = int(c.N)
		if c.Kind != "slop" {
			out.Total += int(c.N)
		}
	}
	out.People, err = s.q.Reactors(ctx, ReactorsParams{PostID: postID, Lim: int32(limit)})
	return out, err
}
