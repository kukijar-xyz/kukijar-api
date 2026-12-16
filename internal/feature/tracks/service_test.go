package tracks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Learning Inference Engineering": "learning-inference-engineering",
		"  C++ & Rust!! ":                "c-rust",
		"Учу корейский":                  "",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreate(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "Orkan"}); err != nil {
		t.Fatal(err)
	}

	in := CreateInput{Title: " Learning  Inference ", Description: "Serving LLMs", Topics: []string{"Inference Engineering", "GPUs", "GPUs"}}
	tr, err := s.Create(ctx, a, in)
	if err != nil || tr.Slug != "learning-inference" || tr.Title != "Learning Inference" || tr.Status != "active" {
		t.Fatalf("create: %+v %v", tr, err)
	}
	again, _ := s.Create(ctx, a, in)
	third, _ := s.Create(ctx, a, in)
	if again.Slug != "learning-inference-2" || third.Slug != "learning-inference-3" {
		t.Fatalf("slugs: %s %s", again.Slug, third.Slug)
	}

	got, err := s.BySlug(ctx, "ORKAN", "learning-inference")
	if err != nil || got.Topics != "GPUs, Inference Engineering" {
		t.Fatalf("by slug: %+v %v", got, err)
	}
	if _, err := s.BySlug(ctx, "orkan", "nope"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("missing track: %v", err)
	}
	list, _ := s.ByOwner(ctx, a.UserID)
	if len(list) != 3 {
		t.Fatalf("by owner: %d", len(list))
	}

	other := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000009"}
	if err := s.SetStatus(ctx, other, tr.ID, "paused"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("stranger paused a track: %v", err)
	}
	if err := s.SetStatus(ctx, a, tr.ID, "done"); err == nil {
		t.Fatal("bad status accepted")
	}
	if err := s.SetStatus(ctx, a, tr.ID, "completed"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.BySlug(ctx, "orkan", tr.Slug); got.Status != "completed" {
		t.Fatalf("status: %s", got.Status)
	}

	var ve *apperr.ValidationError
	if own, err := s.Create(ctx, a, CreateInput{Title: "Whatever", Slug: "my-link"}); err != nil || own.Slug != "my-link" {
		t.Fatalf("chosen slug: %+v %v", own, err)
	}
	for _, bad := range []CreateInput{{Title: " "}, {Title: "x", Slug: "my-link"}, {Title: "x", Slug: "Bad--Link"}, {Title: "x", Description: strings.Repeat("a", 201)}, {Title: "x", Topics: []string{"a", "b", "c", "d"}}, {Title: "x", Topics: []string{"!!!"}}} {
		if _, err := s.Create(ctx, a, bad); !errors.As(err, &ve) {
			t.Errorf("%+v: want validation error, got %v", bad, err)
		}
	}

	// Editing: owner only, the link stays, topics are replaced.
	if _, err := s.Owned(ctx, other, tr.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("stranger opened the edit form: %v", err)
	}
	if err := s.Update(ctx, other, tr.ID, CreateInput{Title: "Mine now"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("stranger edited a track: %v", err)
	}
	if err := s.Update(ctx, a, tr.ID, CreateInput{Title: " "}); !errors.As(err, &ve) {
		t.Fatalf("empty title saved: %v", err)
	}
	if err := s.Update(ctx, a, tr.ID, CreateInput{Title: "  Serving  LLMs ", Description: "vLLM", Topics: []string{"CUDA"}, Slug: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Owned(ctx, a, tr.ID); err != nil || got.Title != "Serving LLMs" || got.Description != "vLLM" || got.Topics != "CUDA" || got.Slug != "learning-inference" {
		t.Fatalf("after edit: %+v %v", got, err)
	}

	// A track in a book club: the club sets its name, so the owner can't edit it.
	if _, err := pool.Exec(ctx, `INSERT INTO clubs (id, slug, host_id, title, question, starts_on, pace_days, cap) VALUES ('c', 'c', $1, 'Book', 'Why?', now(), 7, 30)`, a.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO club_members (club_id, user_id, track_id) VALUES ('c', $1, $2)`, a.UserID, again.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.BySlug(ctx, "orkan", again.Slug); err != nil || !got.Club {
		t.Fatalf("club track: %+v %v", got, err)
	}
	if _, err := s.Editable(ctx, a, again.ID); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("club track opened the edit form: %v", err)
	}
	if err := s.Update(ctx, a, again.ID, CreateInput{Title: "Renamed"}); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("club track edited: %v", err)
	}
	if _, err := s.Editable(ctx, a, tr.ID); err != nil {
		t.Fatalf("own track: %v", err)
	}
}
