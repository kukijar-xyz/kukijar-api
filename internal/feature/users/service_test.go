package users

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestOnboard(t *testing.T) {
	s := NewService(dbtest.Pool(t))
	ctx := context.Background()
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}

	if _, err := s.Get(ctx, a.UserID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	u, err := s.Onboard(ctx, a, OnboardInput{Handle: "@Orkan", DisplayName: " Orkan "})
	if err != nil || u.Handle != "orkan" || u.DisplayName != "Orkan" || !slices.Contains(Colors, u.Color) {
		t.Fatalf("onboard: %+v %v", u, err)
	}
	if !u.Probation {
		t.Fatalf("new users start on probation: %+v", u)
	}
	again, err := s.Onboard(ctx, a, OnboardInput{Handle: "other", DisplayName: "X"})
	if err != nil || again.Handle != "orkan" {
		t.Fatalf("second onboard should return existing: %+v %v", again, err)
	}

	cases := []struct {
		field string
		in    OnboardInput
	}{
		{"handle", OnboardInput{Handle: "ORKAN", DisplayName: "B"}}, // case-insensitive duplicate
		{"handle", OnboardInput{Handle: "a b", DisplayName: "B"}},
		{"handle", OnboardInput{Handle: "admin", DisplayName: "B"}},
		{"display_name", OnboardInput{Handle: "bee", DisplayName: "  "}},
		{"color", OnboardInput{Handle: "bee", DisplayName: "B", Color: "red"}},
	}
	for _, c := range cases {
		var ve *apperr.ValidationError
		if _, err := s.Onboard(ctx, b, c.in); !errors.As(err, &ve) || ve.Field != c.field {
			t.Errorf("%+v: want %s error, got %v", c.in, c.field, err)
		}
	}
	if err := s.CheckHandle(ctx, "ORKAN"); err == nil {
		t.Error("CheckHandle: taken handle reported free")
	}
	if err := s.CheckHandle(ctx, "bee"); err != nil {
		t.Errorf("CheckHandle: free handle: %v", err)
	}
	if u, err := s.Onboard(ctx, b, OnboardInput{Handle: "bee", DisplayName: "B", Color: "green"}); err != nil || u.Color != "green" {
		t.Errorf("picked color: %+v %v", u, err)
	}
	if _, err := s.Onboard(ctx, nil, OnboardInput{}); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("nil actor: %v", err)
	}
}

func TestUpdateProfile(t *testing.T) {
	s := NewService(dbtest.Pool(t))
	ctx := context.Background()
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := s.UpdateProfile(ctx, a, ProfileInput{DisplayName: "A", Color: "teal"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("no profile yet: %v", err)
	}
	s.Onboard(ctx, a, OnboardInput{Handle: "amira", DisplayName: "Amira", Color: "violet"})
	for _, in := range []ProfileInput{{DisplayName: "  ", Color: "teal"}, {DisplayName: "A", Color: "red"},
		{DisplayName: "A", Color: "teal", Bio: string(make([]rune, 161))},
		{DisplayName: "A\u0000b", Color: "teal"}, {DisplayName: strings.Repeat("a", 51), Color: "teal"}} {
		var ve *apperr.ValidationError
		if _, err := s.UpdateProfile(ctx, a, in); !errors.As(err, &ve) {
			t.Errorf("%+v: want validation error, got %v", in, err)
		}
	}
	u, err := s.UpdateProfile(ctx, a, ProfileInput{DisplayName: " Amira   Haddad ", Bio: " Ottoman records \n", Color: "orange"})
	if err != nil || u.DisplayName != "Amira Haddad" || u.Bio != "Ottoman records" || u.Color != "orange" || u.Handle != "amira" {
		t.Fatalf("update: %+v %v", u, err)
	}
	if _, err := s.UpdateProfile(ctx, nil, ProfileInput{}); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}
}

func TestSignIn(t *testing.T) {
	s := NewService(dbtest.Pool(t))
	ctx := context.Background()

	gh, err := s.SignIn(ctx, "github", "42", "a@x.com")
	if err != nil || gh == "" {
		t.Fatalf("first sign-in: %q %v", gh, err)
	}
	if again, err := s.SignIn(ctx, "github", "42", "changed@x.com"); err != nil || again != gh {
		t.Fatalf("same account must keep its id: %q %v", again, err)
	}
	if g, err := s.SignIn(ctx, "google", "g-1", "A@X.com"); err != nil || g != gh {
		t.Fatalf("same verified email must link to the same person: %q want %q, %v", g, gh, err)
	}
	other, err := s.SignIn(ctx, "google", "g-2", "")
	if err != nil || other == gh {
		t.Fatalf("no email: want a new person, got %q %v", other, err)
	}
	if again, _ := s.SignIn(ctx, "google", "g-3", ""); again == other {
		t.Fatal("unverified (empty) emails must never link people")
	}
}
