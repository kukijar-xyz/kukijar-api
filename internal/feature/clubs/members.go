package clubs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

const (
	MaxAnswer   = 1000
	MaxDeclines = 2
	DeclineWait = 7 * 24 * time.Hour
)

// Why a request or a decision fails; each is an apperr.ErrForbidden.
var (
	ErrMember   = fmt.Errorf("%w: you are already in this read", apperr.ErrForbidden)
	ErrPending  = fmt.Errorf("%w: you already asked to join", apperr.ErrForbidden)
	ErrClosed   = fmt.Errorf("%w: this read takes no new members", apperr.ErrForbidden)
	ErrBlocked  = fmt.Errorf("%w: the host declined your request twice, so you can't ask again", apperr.ErrForbidden)
	ErrFull     = fmt.Errorf("%w: this read is full", apperr.ErrForbidden)
	ErrHostStay = fmt.Errorf("%w: hosts can't leave their read", apperr.ErrForbidden)
)

// Request asks the host of the read at slug to let actor join, with an answer to the host's question
// and a name for actor's club track.
func (s *Service) Request(ctx context.Context, actor *auth.Actor, slug, answer, trackName string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	answer, trackName = strings.TrimSpace(answer), strings.Join(strings.Fields(trackName), " ")
	var errs []error
	if answer == "" || utf8.RuneCountInString(answer) > MaxAnswer {
		errs = append(errs, apperr.Invalid("answer", fmt.Sprintf("Answer the question, up to %d characters", MaxAnswer)))
	}
	// The same rule as a track title (tracks.clean): Approve creates the track from it.
	if trackName == "" || utf8.RuneCountInString(trackName) > 80 {
		errs = append(errs, apperr.Invalid("track_name", "Give the track a name up to 80 characters"))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	var clubID string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.ClubBySlug(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		chapters, err := q.ChapterCount(ctx, c.ID)
		if err != nil {
			return err
		}
		if c.HostID == nil || !c.RequestsOpen(int(chapters), Today()) {
			return ErrClosed
		}
		// A host whose trust fell below Steady takes nobody new.
		trust, err := q.UserTrust(ctx, *c.HostID)
		if err != nil {
			return err
		}
		if level, _ := users.TrustLevel(trust); level < trustSteady {
			return ErrClosed
		}
		if _, err := q.MemberTrack(ctx, MemberTrackParams{ClubID: c.ID, UserID: actor.UserID}); err == nil {
			return ErrMember
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		r, err := q.GetRequest(ctx, GetRequestParams{ClubID: c.ID, UserID: actor.UserID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case r.Status == "pending":
			return ErrPending
		case r.Declines >= MaxDeclines:
			return ErrBlocked
		case time.Now().Before(r.AskAgain()):
			return fmt.Errorf("%w: the host declined your request. You can ask again on %s", apperr.ErrForbidden, r.AskAgain().UTC().Format("Jan 2"))
		}
		if err := q.UpsertRequest(ctx, UpsertRequestParams{ClubID: c.ID, UserID: actor.UserID, Answer: &answer, TrackName: trackName}); err != nil {
			return err
		}
		hostTrack, err := q.MemberTrack(ctx, MemberTrackParams{ClubID: c.ID, UserID: *c.HostID})
		if err != nil {
			return err
		}
		clubID = c.ID
		return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.ClubRequest,
			Recipient: *c.HostID, Actor: actor.UserID, TrackID: hostTrack})
	})
	if err == nil {
		analytics.Capture(actor.UserID, "read_join_requested", analytics.Props{"club_id": clubID})
	}
	return err
}

// AskAgain is when a declined person may ask to join again; the zero time once the host declined them MaxDeclines times.
func (r ClubRequest) AskAgain() time.Time {
	if r.Declines >= MaxDeclines {
		return time.Time{}
	}
	return r.UpdatedAt.Add(DeclineWait)
}

// Approve lets userID into the read. Their track gets the host track's topics, so every club kuki shows
// under the club's topics.
func (s *Service) Approve(ctx context.Context, actor *auth.Actor, slug, userID string) error {
	props := analytics.Props{}
	err := s.asHost(ctx, actor, slug, func(q *Queries, tx pgx.Tx, c Club, hostTrack string) error {
		trackName, err := q.DeletePendingRequest(ctx, DeletePendingRequestParams{ClubID: c.ID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		n, err := q.MemberCount(ctx, c.ID)
		if err != nil {
			return err
		}
		if n >= c.Cap {
			return ErrFull
		}
		topics, err := q.TrackTopicNames(ctx, hostTrack)
		if err != nil {
			return err
		}
		if err := addMember(ctx, tx, c, userID, trackName, topics); err != nil {
			return err
		}
		// The main measure: do members on probation at join leave it before the read ends?
		u, err := q.LockHost(ctx, userID)
		if err != nil {
			return err
		}
		props["club_id"], props["probation"] = c.ID, u.Probation
		return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.ClubApproved,
			Recipient: userID, Actor: actor.UserID, TrackID: hostTrack})
	})
	if err == nil {
		analytics.Capture(userID, "read_joined", props)
	}
	return err
}

// Decline says no to a pending request, without a notice. The host's second no is final.
func (s *Service) Decline(ctx context.Context, actor *auth.Actor, slug, userID string) error {
	return s.asHost(ctx, actor, slug, func(q *Queries, _ pgx.Tx, c Club, _ string) error {
		n, err := q.DeclineRequest(ctx, DeclineRequestParams{ClubID: c.ID, UserID: userID})
		if err == nil && n == 0 {
			return apperr.ErrNotFound
		}
		return err
	})
}

// Leave takes actor out of the read. Their track and kukis stay, as a normal track.
func (s *Service) Leave(ctx context.Context, actor *auth.Actor, slug string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	var clubID string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.LockClub(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if c.HostID != nil && *c.HostID == actor.UserID {
			return ErrHostStay
		}
		clubID = c.ID
		return detach(ctx, q, c, actor.UserID)
	})
	if err == nil {
		analytics.Capture(actor.UserID, "read_left", analytics.Props{"club_id": clubID, "removed": false})
	}
	return err
}

// Remove takes a member out of the read and tells them.
func (s *Service) Remove(ctx context.Context, actor *auth.Actor, slug, userID string) error {
	var clubID string
	err := s.asHost(ctx, actor, slug, func(q *Queries, tx pgx.Tx, c Club, hostTrack string) error {
		if userID == actor.UserID {
			return ErrHostStay
		}
		if err := detach(ctx, q, c, userID); err != nil {
			return err
		}
		clubID = c.ID
		return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.ClubRemoved,
			Recipient: userID, Actor: actor.UserID, TrackID: hostTrack})
	})
	if err == nil {
		analytics.Capture(userID, "read_left", analytics.Props{"club_id": clubID, "removed": true})
	}
	return err
}

// End opens every chapter now and closes requests. The tracks and kukis stay.
func (s *Service) End(ctx context.Context, actor *auth.Actor, slug string) error {
	var clubID string
	err := s.asHost(ctx, actor, slug, func(q *Queries, _ pgx.Tx, c Club, _ string) error {
		clubID = c.ID
		return q.EndClub(ctx, c.ID)
	})
	if err == nil {
		// shortcut: only an early end sends read_ended; a read that ends on schedule has its end date in the DB. Add a cron event if PostHog needs it.
		analytics.Capture(actor.UserID, "read_ended", analytics.Props{"club_id": clubID, "early": true})
	}
	return err
}

// asHost runs fn in a transaction with the read locked, when actor hosts it.
func (s *Service) asHost(ctx context.Context, actor *auth.Actor, slug string, fn func(q *Queries, tx pgx.Tx, c Club, hostTrack string) error) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.LockClub(ctx, slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		if c.HostID == nil || *c.HostID != actor.UserID {
			return apperr.ErrForbidden
		}
		hostTrack, err := q.MemberTrack(ctx, MemberTrackParams{ClubID: c.ID, UserID: actor.UserID})
		if err != nil {
			return err
		}
		return fn(q, tx, c, hostTrack)
	})
}

// detach makes a member's track a normal track again: the steps lose their chapters, so the kukis
// leave the chapter pages and the owner can edit the roadmap.
func detach(ctx context.Context, q *Queries, c Club, userID string) error {
	track, err := q.DeleteMember(ctx, DeleteMemberParams{ClubID: c.ID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrNotFound
	} else if err != nil {
		return err
	}
	return q.UnlinkSteps(ctx, track)
}
