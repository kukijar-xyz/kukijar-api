package posts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func TestPosts(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	s := NewService(pool, us, markdown.New(""))

	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}
	for i, x := range []*auth.Actor{a, b} {
		if _, err := us.Onboard(ctx, x, users.OnboardInput{Handle: fmt.Sprintf("user%d", i), DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
	}
	stranger := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000009"} // signed in, no profile yet
	if _, err := s.Create(ctx, stranger, CreateInput{Content: md("hi")}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("someone without a profile posted: %v", err)
	}
	pool.Exec(ctx, "UPDATE users SET probation = false")
	tr, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "Inference"})
	other, _ := ts.Create(ctx, b, tracks.CreateInput{Title: "Theirs"})

	var ve *apperr.ValidationError
	bad := []CreateInput{
		{TrackID: tr.ID, Content: md(" ", "")},
		{TrackID: tr.ID, Content: md(strings.Split(strings.Repeat("x,", 11), ",")...)},
		{TrackID: tr.ID, Content: md(strings.Repeat("é", 1001))},
		{TrackID: other.ID, Content: md("not my track")},
	}
	for _, in := range bad {
		if _, err := s.Create(ctx, a, in); !errors.As(err, &ve) {
			t.Errorf("%d chunks: want validation error, got %v", len(in.Content.Chunks), err)
		}
	}

	var ids []string
	for i := 1; i <= 3; i++ {
		p, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: md(fmt.Sprintf("Post **%d**", i), "", "second chunk")})
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("post-%d-%s", i, strings.ToLower(p.ID[20:])); p.Slug != want {
			t.Fatalf("slug %q, want %q", p.Slug, want)
		}
		ids = append(ids, p.ID)
	}
	if _, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: md("4th")}); !errors.Is(err, apperr.ErrRateLimited) {
		t.Fatalf("4th post in a day: %v", err)
	}
	if left, limit, _ := s.Allowance(ctx, a); left != 0 || limit != 3 {
		t.Fatalf("allowance %d of %d", left, limit)
	}
	// posts from before the viewer's midnight no longer count
	shift := (time.Since(dayStart(ctx, time.Now())) + time.Minute).String()
	pool.Exec(ctx, "UPDATE posts SET created_at = created_at - $1::interval WHERE author_id = $2", shift, a.UserID)
	if left, _, _ := s.Allowance(ctx, a); left != 3 {
		t.Fatalf("allowance after midnight %d", left)
	}
	pool.Exec(ctx, "UPDATE posts SET created_at = created_at + $1::interval WHERE author_id = $2", shift, a.UserID)
	if got := dayStart(WithZone(ctx, ZoneOf("Asia/Baku")), time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, ZoneOf("Asia/Baku"))) {
		t.Fatalf("Baku day starts %v", got)
	}
	pool.Exec(ctx, "UPDATE users SET probation = true WHERE id = $1", b.UserID)
	if left, limit, _ := s.Allowance(ctx, b); left != 1 || limit != 1 {
		t.Fatalf("probation allowance %d of %d", left, limit)
	}

	bySlug, err := s.Get(ctx, "post-2-"+strings.ToLower(ids[1][20:]))
	if err != nil || bySlug.Post.ID != ids[1] {
		t.Fatalf("by slug: %v", err)
	}
	th, err := s.Get(ctx, ids[1])
	if err != nil || th.Number != 2 || len(th.Chunks) != 2 || th.Chunks[0].BodyHtml != "<p>Post <strong>2</strong></p>\n" {
		t.Fatalf("thread: %+v %v", th, err)
	}
	if th.Prev == nil || th.Prev.ID != ids[0] || th.Prev.Excerpt != "Post 1" || th.Next == nil || th.Next.ID != ids[2] {
		t.Fatalf("neighbors: %+v %+v", th.Prev, th.Next)
	}
	if th.Total != 3 {
		t.Fatalf("total %d", th.Total)
	}
	feed, err := s.Feed(ctx, tr.ID)
	if err != nil || len(feed) != 3 || feed[0].ID != ids[2] ||
		feed[0].BodyHtml != "<p>Post <strong>3</strong></p>\n\n<p>second chunk</p>\n" {
		t.Fatalf("feed: %+v %v", feed, err)
	}
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("missing post: %v", err)
	}

	// Pagination: add older posts directly, then walk the pages.
	for i := 0; i < 25; i++ {
		pool.Exec(ctx, `WITH p AS (INSERT INTO posts (id, author_id, track_id, created_at)
			VALUES ($1, $2, $3, now() - make_interval(days => $4)) RETURNING id)
			INSERT INTO chunks SELECT id, 1, 'old', '<p>old</p>' FROM p`, fmt.Sprintf("old%02d", i), a.UserID, tr.ID, i+1)
	}
	seen, cursor := 0, ""
	for page := 0; page < 5; page++ {
		cards, next, err := s.ByTrack(ctx, tr.ID, cursor)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(cards)
		if cursor = next; cursor == "" {
			break
		}
	}
	if seen != 28 {
		t.Fatalf("paged through %d posts, want 28", seen)
	}
}

