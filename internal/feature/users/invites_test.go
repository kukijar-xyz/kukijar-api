package users

import (
	"context"
	"errors"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestInvites(t *testing.T) {
	pool := dbtest.Pool(t)
	s := NewService(pool)
	ctx := context.Background()
	lena := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000a"}
	amira := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000b"}
	for _, a := range []*auth.Actor{lena, amira} {
		if _, err := s.Onboard(ctx, a, OnboardInput{Handle: "u" + a.UserID[34:], DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.CreateInvite(ctx, lena, "", "hi"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("user without invites created one: %v", err)
	}
	pool.Exec(ctx, "UPDATE users SET probation = false, invites_left = 1 WHERE id = $1", lena.UserID)
	inv, err := s.CreateInvite(ctx, lena, " Amira ", " Start a track! ")
	if err != nil || len(inv.Code) != 12 || inv.Note != "Start a track!" || inv.ForName != "Amira" {
		t.Fatalf("create: %+v %v", inv, err)
	}
	if _, err := s.CreateInvite(ctx, lena, "", ""); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("invites_left not spent: %v", err)
	}

	view, err := s.Invite(ctx, inv.Code)
	if err != nil || view.State != InviteValid || view.Inviter.ID != lena.UserID {
		t.Fatalf("view: %+v %v", view, err)
	}
	var ve *apperr.ValidationError
	if err := s.AcceptInvite(ctx, lena, inv.Code); !errors.As(err, &ve) {
		t.Fatalf("own invite accepted: %v", err)
	}
	if err := s.AcceptInvite(ctx, amira, "nope"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("unknown code: %v", err)
	}
	if err := s.AcceptInvite(ctx, amira, inv.Code); err != nil {
		t.Fatalf("accept: %v", err)
	}
	u, _ := s.Get(ctx, amira.UserID)
	if u.Probation || u.InvitesLeft != 2 || u.ProbationEndedAt == nil || u.InvitedBy == nil || *u.InvitedBy != lena.UserID {
		t.Fatalf("after accept: a full member with 2 invites, invited by lena: %+v", u)
	}
	if view, _ := s.Invite(ctx, inv.Code); view.State != InviteUsed {
		t.Fatalf("state after use: %s", view.State)
	}

	pool.Exec(ctx, "INSERT INTO invites (code, created_by, expires_at) VALUES ('old', $1, now() - interval '1 day')", lena.UserID)
	if view, _ := s.Invite(ctx, "old"); view.State != InviteExpired {
		t.Fatalf("expired state: %s", view.State)
	}

	// Expired unused invites come back once, when the list is opened.
	mine, err := s.MyInvites(ctx, lena)
	if err != nil || mine.Left != 1 || len(mine.Invites) != 2 {
		t.Fatalf("my invites: %+v %v", mine, err)
	}
	if mine, _ := s.MyInvites(ctx, lena); mine.Left != 1 {
		t.Fatalf("expired invite returned twice: %d", mine.Left)
	}

	// Cancelling a pending invite gives it back; a cancelled invite can't be accepted or cancelled again.
	pending, err := s.CreateInvite(ctx, lena, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptInvite(ctx, amira, pending.Code); !errors.As(err, &ve) {
		t.Fatalf("a full member accepted a second invite: %v", err)
	}
	if err := s.CancelInvite(ctx, amira, pending.Code); !errors.As(err, &ve) {
		t.Fatalf("someone else cancelled it: %v", err)
	}
	if err := s.CancelInvite(ctx, lena, pending.Code); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := s.CancelInvite(ctx, lena, pending.Code); !errors.As(err, &ve) {
		t.Fatalf("cancelled twice: %v", err)
	}
	if mine, _ := s.MyInvites(ctx, lena); mine.Left != 1 {
		t.Fatalf("cancel didn't return the invite: %d", mine.Left)
	}
	if view, _ := s.Invite(ctx, pending.Code); view.State != InviteCancelled {
		t.Fatalf("state after cancel: %s", view.State)
	}
	if err := s.CancelInvite(ctx, lena, inv.Code); !errors.As(err, &ve) {
		t.Fatalf("used invite cancelled: %v", err)
	}
}
