package clubs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestStart(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, nil)
	actor := func(n int) *auth.Actor {
		a := &auth.Actor{UserID: fmt.Sprintf("00000000-0000-0000-0000-0000000000%02d", n)}
		if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: fmt.Sprint("user", n), DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	set := func(a *auth.Actor, sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE users SET "+sql+" WHERE id = $1", a.UserID); err != nil {
			t.Fatal(err)
		}
	}
	input := func() StartInput {
		return StartInput{Title: "  Gödel, Escher,  Bach ", Authors: "Douglas Hofstadter", Question: "Why this book?",
			Chapters: []string{"Introduction", " ", "Three-Part Invention"}, StartsOn: Today(), PaceDays: 14,
			Topics: []string{"Logic"}, TrackName: "Reading GEB"}
	}

	// Host rules: off probation, trust Steady or more.
	host := actor(1)
	if _, err := s.Start(ctx, host, input()); !errors.Is(err, ErrHostProbation) {
		t.Fatalf("on probation: %v", err)
	}
	set(host, "probation = false, trust = 0.7")
	if _, err := s.Start(ctx, host, input()); !errors.Is(err, ErrHostTrust) {
		t.Fatalf("low trust: %v", err)
	}
	if _, err := s.Start(ctx, nil, input()); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}

	// Validation reports each field.
	set(host, "trust = 1.0")
	bad := input()
	bad.Title, bad.Question, bad.PaceDays, bad.StartsOn = "", strings.Repeat("?", MaxQuestion+1), 10, Today().AddDate(0, 0, -1)
	bad.Chapters = make([]string, MaxChapters+1)
	for i := range bad.Chapters {
		bad.Chapters[i] = "c"
	}
	fields := apperr.Fields(func() error { _, err := s.Start(ctx, host, bad); return err }())
	for _, f := range []string{"title", "question", "pace", "starts_on", "chapters"} {
		if fields[f] == "" {
			t.Errorf("want a %s error, got %v", f, fields)
		}
	}

	// A Steady host gets 30 places; the host is the first member, with the chapters as the roadmap.
	c, err := s.Start(ctx, host, input())
	if err != nil {
		t.Fatal(err)
	}
	if c.Cap != CapSteady || c.Slug != "g-del-escher-bach" || c.Title != "Gödel, Escher, Bach" {
		t.Fatalf("club: %+v", c)
	}
	var steps, linked, topics int
	var trackTitle string
	if err := pool.QueryRow(ctx, `SELECT t.title,
			(SELECT count(*) FROM roadmap_steps s WHERE s.track_id = t.id),
			(SELECT count(*) FROM roadmap_steps s JOIN club_chapters ch ON ch.id = s.chapter_id AND ch.position = s.position AND ch.title = s.title WHERE s.track_id = t.id),
			(SELECT count(*) FROM track_topics tt WHERE tt.track_id = t.id)
		FROM club_members m JOIN tracks t ON t.id = m.track_id WHERE m.club_id = $1 AND m.user_id = $2`, c.ID, host.UserID).
		Scan(&trackTitle, &steps, &linked, &topics); err != nil {
		t.Fatal(err)
	}
	if trackTitle != "Reading GEB" || steps != 2 || linked != 2 || topics != 1 {
		t.Fatalf("host track %q: %d steps, %d linked, %d topics", trackTitle, steps, linked, topics)
	}

	// One active read per host, until it ends.
	if _, err := s.Start(ctx, host, input()); !errors.Is(err, ErrHostBusy) {
		t.Fatalf("second read: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE clubs SET starts_on = $2 WHERE id = $1`, c.ID, Today().AddDate(0, 0, -28)); err != nil {
		t.Fatal(err)
	}
	c2, err := s.Start(ctx, host, input())
	if err != nil || c2.Slug != "g-del-escher-bach-2" {
		t.Fatalf("after the first read ended: %v %+v", err, c2)
	}

	// A Trusted host gets 50; a bad track name is the track_name field.
	trusted := actor(2)
	set(trusted, "probation = false, trust = 1.5")
	in := input()
	in.TrackName = " "
	if _, err := s.Start(ctx, trusted, in); apperr.Fields(err)["track_name"] == "" {
		t.Fatalf("empty track name: %v", err)
	}
	if c, err := s.Start(ctx, trusted, input()); err != nil || c.Cap != CapTrusted {
		t.Fatalf("trusted cap: %v %+v", err, c)
	}
}

func TestUniqueSlugSkipsRoutes(t *testing.T) {
	pool := dbtest.Pool(t)
	q := New(pool)
	for base, want := range map[string]string{"new": "new-2", "": "read"} {
		if got, err := uniqueSlug(context.Background(), q, base); err != nil || got != want {
			t.Errorf("%q: %q %v", base, got, err)
		}
	}
}
