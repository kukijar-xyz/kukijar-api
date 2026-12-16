package users

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

type InviteState string

const (
	InviteValid     InviteState = "valid"
	InviteUsed      InviteState = "used"
	InviteExpired   InviteState = "expired"
	InviteCancelled InviteState = "cancelled"
)

type InviteView struct {
	Code      string
	Inviter   User
	Note      string
	ExpiresAt time.Time
	State     InviteState
}

// InviteStateAt is the invite's state at the given time.
func InviteStateAt(inv Invite, now time.Time) InviteState {
	switch {
	case inv.UsedBy != nil:
		return InviteUsed
	case inv.CancelledAt != nil:
		return InviteCancelled
	case !now.Before(inv.ExpiresAt):
		return InviteExpired
	}
	return InviteValid
}

// Invite returns an invite for its landing page, or apperr.ErrNotFound.
func (s *Service) Invite(ctx context.Context, code string) (*InviteView, error) {
	row, err := s.q.GetInvite(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &InviteView{Code: code, Inviter: row.User, Note: row.Invite.Note, ExpiresAt: row.Invite.ExpiresAt,
		State: InviteStateAt(row.Invite, time.Now())}, nil
}

// CreateInvite spends one of the actor's invites. Only full members have invites.
// forName is a private label for the creator; note is shown on the invite page.
func (s *Service) CreateInvite(ctx context.Context, actor *auth.Actor, forName, note string) (*Invite, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	note, forName = strings.TrimSpace(note), strings.TrimSpace(forName)
	if utf8.RuneCountInString(forName) > 80 {
		return nil, apperr.Invalid("for_name", "Keep the name under 80 characters")
	}
	if utf8.RuneCountInString(note) > 280 {
		return nil, apperr.Invalid("note", "Keep the note under 280 characters")
	}
	var inv Invite
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.SpendInvite(ctx, actor.UserID)
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.ErrForbidden
		}
		inv, err = q.CreateInvite(ctx, CreateInviteParams{Code: rand.Text()[:12], CreatedBy: actor.UserID, Note: note, ForName: forName})
		return err
	})
	if err == nil {
		analytics.Capture(actor.UserID, "invite_created", analytics.Props{"has_note": note != ""})
	}
	return &inv, err
}

// AcceptInvite ends the actor's probation, with its 2 invites, and records who vouched for them. Each invite works once.
func (s *Service) AcceptInvite(ctx context.Context, actor *auth.Actor, code string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	var inviter string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		u, err := q.GetUser(ctx, actor.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrForbidden // must finish onboarding first
		} else if err != nil {
			return err
		}
		inv, err := q.LockInvite(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		} else if err != nil {
			return err
		}
		switch {
		case InviteStateAt(inv, time.Now()) != InviteValid:
			return apperr.Invalid("invite", "This invite can't be used anymore")
		case inv.CreatedBy == u.ID:
			return apperr.Invalid("invite", "You can't accept your own invite")
		case !u.Probation:
			return apperr.Invalid("invite", "You’re already a full member")
		}
		if err := q.UseInvite(ctx, UseInviteParams{Code: code, UsedBy: &u.ID}); err != nil {
			return err
		}
		if err := q.SetInvitedBy(ctx, SetInvitedByParams{ID: u.ID, InvitedBy: &inv.CreatedBy}); err != nil {
			return err
		}
		if _, err := q.EndProbation(ctx, u.ID); err != nil {
			return err
		}
		inviter = inv.CreatedBy
		return notifications.Notify(ctx, tx, notifications.Event{Kind: notifications.InviteAccepted, Recipient: inv.CreatedBy, Actor: u.ID})
	})
	if err == nil {
		analytics.Capture(actor.UserID, "invite_accepted", analytics.Props{"inviter_id": inviter, "$set": map[string]any{"inviter_id": inviter, "probation": false}})
	}
	return err
}

type MyInvites struct {
	Left      int32
	Probation bool
	Invites   []ListInvitesRow
}

// MyInvites lists the actor's invite links. Expired unused ones are credited back first.
func (s *Service) MyInvites(ctx context.Context, actor *auth.Actor) (*MyInvites, error) {
	if actor == nil {
		return nil, apperr.ErrForbidden
	}
	var out MyInvites
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.ReturnExpiredInvites(ctx, actor.UserID)
		if err != nil {
			return err
		}
		if n > 0 {
			if err := q.GiveInvitesBack(ctx, GiveInvitesBackParams{ID: actor.UserID, InvitesLeft: int32(n)}); err != nil {
				return err
			}
		}
		u, err := q.GetUser(ctx, actor.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrForbidden
		} else if err != nil {
			return err
		}
		out.Left, out.Probation = u.InvitesLeft, u.Probation
		out.Invites, err = q.ListInvites(ctx, actor.UserID)
		return err
	})
	return &out, err
}

// CancelInvite voids a pending invite and gives it back to its creator.
func (s *Service) CancelInvite(ctx context.Context, actor *auth.Actor, code string) error {
	if actor == nil {
		return apperr.ErrForbidden
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.CancelInvite(ctx, CancelInviteParams{Code: code, CreatedBy: actor.UserID})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.Invalid("invite", "This invite can't be cancelled anymore")
		}
		return q.GiveInvitesBack(ctx, GiveInvitesBackParams{ID: actor.UserID, InvitesLeft: 1})
	})
}
