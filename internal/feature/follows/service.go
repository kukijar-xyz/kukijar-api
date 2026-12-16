// Package follows records who follows which tracks. A follow with no track means all of an
// author's tracks, including future ones; following selected tracks is the main option.
package follows

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

type Service struct {
	pool *pgxpool.Pool
	q    *Queries
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, q: New(pool)} }

// State is what the actor follows of one author.
type State struct {
	All    bool
	Tracks []string // selected track IDs when not All
}

func (st State) Follows(trackID string) bool { return st.All || slices.Contains(st.Tracks, trackID) }
func (st State) Any() bool                   { return st.All || len(st.Tracks) > 0 }

func (s *Service) Of(ctx context.Context, actor *auth.Actor, authorID string) (State, error) {
	var st State
	if actor == nil {
		return st, nil
	}
	rows, err := s.q.ListFollowsOfAuthor(ctx, ListFollowsOfAuthorParams{FollowerID: actor.UserID, AuthorID: authorID})
	for _, t := range rows {
		if t == nil {
			st.All = true
		} else {
			st.Tracks = append(st.Tracks, *t)
		}
	}
	return st, err
}

// Set replaces what the actor follows of an author: all tracks, the given ones, or nothing.
func (s *Service) Set(ctx context.Context, actor *auth.Actor, authorID string, st State) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if actor.UserID == authorID {
		return apperr.Invalid("author", "You can’t follow yourself")
	}
	var had bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		owned, err := q.TrackIDsOfOwner(ctx, authorID)
		if err != nil {
			return err
		}
		prev, err := q.ListFollowsOfAuthor(ctx, ListFollowsOfAuthorParams{FollowerID: actor.UserID, AuthorID: authorID})
		if err != nil {
			return err
		}
		hadAll := slices.Contains(prev, nil)
		had = len(prev) > 0
		hadTrack := func(t string) bool {
			return hadAll || slices.ContainsFunc(prev, func(p *string) bool { return p != nil && *p == t })
		}
		// Only new follows notify; unfollowing retracts (below), narrowing does nothing.
		notify := func(e notifications.Event) error {
			e.Kind, e.Recipient, e.Actor = notifications.Follow, authorID, actor.UserID
			return notifications.Notify(ctx, tx, e)
		}
		if err := q.DeleteFollowsOfAuthor(ctx, DeleteFollowsOfAuthorParams{FollowerID: actor.UserID, AuthorID: authorID}); err != nil {
			return err
		}
		// Undone follows take their notice back; narrowing all tracks to some keeps the "all" one.
		var gone []string
		for _, p := range prev {
			switch {
			case p == nil && !st.Any():
				gone = append(gone, "all")
			case p != nil && !st.Follows(*p):
				gone = append(gone, *p)
			}
		}
		if err := notifications.Retract(ctx, tx, authorID, actor.UserID, gone); err != nil {
			return err
		}
		if st.All {
			if err := q.InsertFollow(ctx, InsertFollowParams{ID: ulid.Make().String(), FollowerID: actor.UserID, AuthorID: authorID}); err != nil || hadAll {
				return err
			}
			return notify(notifications.Event{All: true})
		}
		for _, t := range st.Tracks {
			if !slices.Contains(owned, t) {
				return apperr.Invalid("tracks", "Pick tracks from this person")
			}
			if err := q.InsertFollow(ctx, InsertFollowParams{ID: ulid.Make().String(), FollowerID: actor.UserID, AuthorID: authorID, TrackID: &t}); err != nil {
				return err
			}
			if err := q.DismissPrompt(ctx, DismissPromptParams{FollowerID: actor.UserID, TrackID: t}); err != nil {
				return err
			}
			if !hadTrack(t) {
				if err := notify(notifications.Event{TrackID: t}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		mode := map[bool]string{true: "all", false: "selected"}[st.All]
		if !st.Any() {
			mode = "none"
		}
		event := "follow_changed"
		if !had && st.Any() {
			event = "follow_created"
		}
		analytics.Capture(actor.UserID, event, analytics.Props{"author_id": authorID, "mode": mode, "track_count": len(st.Tracks)})
	}
	return err
}

// Toggle follows or unfollows one track. Unfollowing a track of an all-tracks follow keeps the others.
func (s *Service) Toggle(ctx context.Context, actor *auth.Actor, trackID string, follow bool) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	owner, err := s.q.TrackOwner(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrNotFound
	} else if err != nil {
		return err
	}
	st, err := s.Of(ctx, actor, owner)
	if err != nil || st.Follows(trackID) == follow {
		return err
	}
	if st.All { // only reachable when unfollowing: keep every other track
		owned, err := s.q.TrackIDsOfOwner(ctx, owner)
		if err != nil {
			return err
		}
		st = State{Tracks: owned}
	}
	if follow {
		st.Tracks = append(st.Tracks, trackID)
	} else {
		st.Tracks = slices.DeleteFunc(st.Tracks, func(t string) bool { return t == trackID })
	}
	return s.Set(ctx, actor, owner, st)
}

// Followed lists every track in the actor's feed.
func (s *Service) Followed(ctx context.Context, actor *auth.Actor) ([]FollowedTracksRow, error) {
	return s.q.FollowedTracks(ctx, actor.UserID)
}

// Prompts are new tracks from authors the actor follows selectively, not yet answered.
func (s *Service) Prompts(ctx context.Context, actor *auth.Actor) ([]PendingPromptsRow, error) {
	return s.q.PendingPrompts(ctx, actor.UserID)
}

// AnswerPrompt adds the track ("Add track") or just hides the prompt ("Not now").
func (s *Service) AnswerPrompt(ctx context.Context, actor *auth.Actor, trackID string, add bool) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	if add {
		if err := s.Toggle(ctx, actor, trackID, true); err != nil {
			return err
		}
	}
	return s.q.DismissPrompt(ctx, DismissPromptParams{FollowerID: actor.UserID, TrackID: trackID})
}

// Followers is who sees a track in their feed, newest first. Only the track's owner may see it:
// nobody else ever gets follower counts or lists.
type Followers struct {
	Total, AllTracks int // AllTracks of Total follow every track of the owner
	People           []TrackFollowersRow
}

// TrackFollowers lists a track's followers for its owner, at most limit of them.
func (s *Service) TrackFollowers(ctx context.Context, actor *auth.Actor, ownerID, trackID string, limit int) (Followers, error) {
	var f Followers
	if actor == nil || actor.UserID != ownerID {
		return f, apperr.ErrForbidden
	}
	c, err := s.q.TrackFollowerCounts(ctx, TrackFollowerCountsParams{OwnerID: ownerID, TrackID: &trackID})
	if err != nil {
		return f, err
	}
	f.Total, f.AllTracks = int(c.Total), int(c.AllTracks)
	f.People, err = s.q.TrackFollowers(ctx, TrackFollowersParams{OwnerID: ownerID, TrackID: &trackID, Lim: int32(limit)})
	return f, err
}
