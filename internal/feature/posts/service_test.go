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

func TestUpdateAndImageCap(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	s := NewService(pool, us, markdown.New("/media/"))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "aaa", DisplayName: "A"})
	us.Onboard(ctx, b, users.OnboardInput{Handle: "bbb", DisplayName: "B"})
	pool.Exec(ctx, "UPDATE users SET probation = false")
	tr, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "T"})

	pic := func(n int) []Block {
		var out []Block
		for i := range n {
			id := fmt.Sprintf("IMG%d", i)
			pool.Exec(ctx, "INSERT INTO post_images (id, owner_id, storage_path, width, height) VALUES ($1, $2, $3, 1, 1) ON CONFLICT DO NOTHING",
				id, a.UserID, a.UserID+"/"+id+".png")
			out = append(out, Block{ID: id, Type: "picture", ImageID: id, Alt: "a photo"})
		}
		return out
	}
	five := Content{Chunks: []ChunkContent{NewChunk("", "x", pic(3)), NewChunk("", "", pic(5)[3:])}}
	var ve *apperr.ValidationError
	if _, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: five}); !errors.As(err, &ve) {
		t.Fatalf("5 images accepted: %v", err)
	}
	theirs := Content{Chunks: []ChunkContent{NewChunk("", "", []Block{{Type: "picture", ImageID: "NOTMINE"}})}}
	if _, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: theirs}); !errors.As(err, &ve) {
		t.Fatalf("unknown image accepted: %v", err)
	}
	// RenderChunk applies the same per-chunk rules on its own (comments use it).
	rmd, html, ids, err := s.RenderChunk(ctx, a.UserID, NewChunk("", "hi", pic(1)))
	if err != nil || len(ids) != 1 || ids[0] != "IMG0" || !strings.Contains(html, "<img ") || !strings.Contains(rmd, "hi") {
		t.Fatalf("RenderChunk: %v %q %v", err, html, ids)
	}
	if _, _, _, err := s.RenderChunk(ctx, b.UserID, NewChunk("", "", pic(1))); !errors.As(err, &ve) {
		t.Fatalf("RenderChunk took another person's picture: %v", err)
	}
	if _, _, _, err := s.RenderChunk(ctx, a.UserID, NewChunk("", strings.Repeat("x", 1001), nil)); !errors.As(err, &ve) {
		t.Fatalf("RenderChunk took 1,001 characters: %v", err)
	}
	// 1,000 characters plus picture descriptions and formatting is still within the limit.
	four := Content{Chunks: []ChunkContent{NewChunk("", "**"+strings.Repeat("x", 1000)+"**", pic(4))}}
	p, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: four})
	id := p.ID
	if err != nil {
		t.Fatalf("4 images: %v", err)
	}
	var attached int
	pool.QueryRow(ctx, "SELECT count(*) FROM post_images WHERE post_id = $1", id).Scan(&attached)
	if attached != 4 {
		t.Fatalf("%d pictures attached to the post", attached)
	}

	if _, err := s.Update(ctx, b, id, md("hijack")); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("other user edited: %v", err)
	}
	if _, err := s.Update(ctx, a, "nope", md("x")); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("missing post: %v", err)
	}
	if reopened, err := s.Update(ctx, a, id, md("Fixed **typo**", "", "new chunk")); err != nil || reopened {
		t.Fatal(err)
	}
	th, _ := s.Get(ctx, id)
	if len(th.Chunks) != 2 || th.Chunks[0].BodyHtml != "<p>Fixed <strong>typo</strong></p>\n" || !th.Post.UpdatedAt.After(th.Post.CreatedAt) {
		t.Fatalf("after update: %+v", th)
	}
	if left, _, _ := s.Allowance(ctx, a); left != 2 {
		t.Fatalf("edit counted against the limit: %d left", left)
	}

	// Editing a folded kuki reopens it and drops its Slop; other reactions stay.
	pool.Exec(ctx, "UPDATE posts SET folded = true WHERE id = $1", id)
	pool.Exec(ctx, `INSERT INTO reactions (user_id, post_id, kind, slop_reason, weight) VALUES ($1, $2, 'slop', 'just filler', 1)`, b.UserID, id)
	if reopened, err := s.Update(ctx, a, id, md("Now with my own code")); err != nil || !reopened {
		t.Fatalf("reopened %v: %v", reopened, err)
	}
	var folded bool
	var slops int
	pool.QueryRow(ctx, `SELECT folded, (SELECT count(*) FROM reactions WHERE post_id = $1) FROM posts WHERE id = $1`, id).Scan(&folded, &slops)
	if folded || slops != 0 {
		t.Fatalf("after reopening: folded %v, %d slop", folded, slops)
	}
}

func md(chunks ...string) Content {
	c := Content{V: 1}
	for _, t := range chunks {
		c.Chunks = append(c.Chunks, NewChunk("", t, nil))
	}
	return c
}

// A title names the slug and the slug follows it; old slugs still find the kuki. Untitled kukis keep the
// slug from their first chunk, however the text is edited.
func TestTitleSlugs(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	s := NewService(pool, us, markdown.New(""))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "aaa", DisplayName: "A"})
	pool.Exec(ctx, "UPDATE users SET probation = false")
	tr, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "T"})
	titled := func(title string, chunks ...string) Content { c := md(chunks...); c.Title = title; return c }

	var ve *apperr.ValidationError
	if _, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: titled(strings.Repeat("é", 101), "x")}); !errors.As(err, &ve) {
		t.Fatalf("101-character title: %v", err)
	}
	p, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: titled("  B-tree splits:\n child pointers ", "The body")})
	if err != nil {
		t.Fatal(err)
	}
	tail := strings.ToLower(p.ID[20:])
	if p.Title != "B-tree splits: child pointers" || p.Slug != "b-tree-splits-child-pointers-"+tail {
		t.Fatalf("title %q, slug %q", p.Title, p.Slug)
	}
	first := p.Slug

	// Same title, new text: the URL stays.
	if _, err := s.Update(ctx, a, p.ID, titled("B-tree splits: child pointers", "Edited body")); err != nil {
		t.Fatal(err)
	}
	if th, _ := s.Get(ctx, p.ID); th.Post.Slug != first {
		t.Fatalf("slug moved on a text edit: %q", th.Post.Slug)
	}
	// New title: new slug, and the old one still opens the kuki.
	s.Update(ctx, a, p.ID, titled("Page splits", "Edited body"))
	th, err := s.Get(ctx, first)
	if err != nil || th.Post.ID != p.ID || th.Post.Slug != "page-splits-"+tail {
		t.Fatalf("old slug: %v, %+v", err, th)
	}
	// Title removed: the slug comes from the first chunk again.
	s.Update(ctx, a, p.ID, md("Edited body"))
	if th, _ := s.Get(ctx, p.ID); th.Post.Title != "" || th.Post.Slug != "edited-body-"+tail {
		t.Fatalf("untitled again: %q %q", th.Post.Title, th.Post.Slug)
	}
	if _, err := s.Get(ctx, "something-else-zzzzzz"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("unknown slug: %v", err)
	}

	// Untitled: slug from the first chunk, kept through edits.
	u, _ := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: md("Plain kuki")})
	s.Update(ctx, a, u.ID, md("Different words now"))
	if th, _ := s.Get(ctx, u.ID); th.Post.Slug != u.Slug || !strings.HasPrefix(u.Slug, "plain-kuki-") {
		t.Fatalf("untitled slug %q → %q", u.Slug, th.Post.Slug)
	}
}

func TestPostSteps(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, us, markdown.New(""))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: "aaa", DisplayName: "A"}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`UPDATE users SET probation = false`,
		`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 'one', 'One'), ('t2', $1, 'two', 'Two')`,
		`INSERT INTO roadmaps (track_id) VALUES ('t1'), ('t2')`,
		`INSERT INTO roadmap_steps (id, track_id, position, title) VALUES ('s1', 't1', 1, 'First'), ('s2', 't1', 2, 'Second'), ('x1', 't2', 1, 'Elsewhere')`,
	} {
		if _, err := pool.Exec(ctx, strings.ReplaceAll(sql, "$1", "'"+a.UserID+"'")); err != nil {
			t.Fatal(err)
		}
	}
	with := func(step string, text string) Content { c := md(text); c.StepID = step; return c }

	var ve *apperr.ValidationError
	for _, step := range []string{"x1", "nope"} {
		if _, err := s.Create(ctx, a, CreateInput{TrackID: "t1", Content: with(step, "wrong step")}); !errors.As(err, &ve) || ve.Field != "step" {
			t.Errorf("step %s on t1: %v", step, err)
		}
	}
	p, err := s.Create(ctx, a, CreateInput{TrackID: "t1", Content: with("s2", "on a step")})
	if err != nil || p.StepID == nil || *p.StepID != "s2" {
		t.Fatalf("create on a step: %v %v", err, p.StepID)
	}
	if th, _ := s.Get(ctx, p.ID); th.Step.Title != "Second" || th.Step.Position != 2 {
		t.Errorf("thread step: %+v", th.Step)
	}
	plain, _ := s.Create(ctx, a, CreateInput{TrackID: "t1", Content: md("no step")})
	if th, _ := s.Get(ctx, plain.ID); th.Step.Position != 0 || plain.StepID != nil {
		t.Errorf("no step: %+v", th.Step)
	}

	// Edit moves the kuki to another step, or off its step; never to another track's step.
	step := func() *string {
		var id *string
		pool.QueryRow(ctx, `SELECT step_id FROM posts WHERE id = $1`, p.ID).Scan(&id)
		return id
	}
	if _, err := s.Update(ctx, a, p.ID, with("s1", "moved")); err != nil || step() == nil || *step() != "s1" {
		t.Errorf("move step: %v %v", err, step())
	}
	if _, err := s.Update(ctx, a, p.ID, with("x1", "moved")); !errors.As(err, &ve) || *step() != "s1" {
		t.Errorf("another track's step: %v", err)
	}
	if _, err := s.Update(ctx, a, p.ID, md("no step")); err != nil || step() != nil {
		t.Errorf("clear step: %v %v", err, step())
	}
}

func TestDelete(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	s := NewService(pool, us, markdown.New(""))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}
	for i, x := range []*auth.Actor{a, b} {
		us.Onboard(ctx, x, users.OnboardInput{Handle: fmt.Sprintf("user%d", i), DisplayName: "U"})
	}
	pool.Exec(ctx, "UPDATE users SET probation = false")
	tr, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "Inference"})
	var ids []string
	for i := 1; i <= 3; i++ {
		p, err := s.Create(ctx, a, CreateInput{TrackID: tr.ID, Content: md(fmt.Sprintf("Post %d", i))})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	mid, _ := s.Get(ctx, ids[1])

	for _, who := range []*auth.Actor{b, nil} {
		if err := s.Delete(ctx, who, ids[1]); err == nil {
			t.Fatalf("%v deleted someone else's kuki", who)
		}
	}
	if err := s.Delete(ctx, a, ids[1]); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, a, ids[1]); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	for _, key := range []string{ids[1], mid.Post.Slug} {
		if _, err := s.Get(ctx, key); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("deleted kuki by %q: %v", key, err)
		}
	}
	if _, err := s.Update(ctx, a, ids[1], md("edited")); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("edit of a deleted kuki: %v", err)
	}
	last, _ := s.Get(ctx, ids[2])
	if last.Number != 2 || last.Total != 2 || last.Prev == nil || last.Prev.ID != ids[0] {
		t.Fatalf("track around a deleted kuki: number %d of %d, prev %+v", last.Number, last.Total, last.Prev)
	}
	if cards, _, _ := s.ByTrack(ctx, tr.ID, ""); len(cards) != 2 {
		t.Fatalf("track shows %d kukis", len(cards))
	}
	if feed, _ := s.Feed(ctx, tr.ID); len(feed) != 2 {
		t.Fatalf("RSS shows %d kukis", len(feed))
	}
	if left, _, _ := s.Allowance(ctx, a); left != 0 {
		t.Fatalf("deleting gave back a kuki: %d left", left)
	}

	if err := s.Restore(ctx, b, ids[1]); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("someone else restored: %v", err)
	}
	if err := s.Restore(ctx, a, ids[1]); err != nil {
		t.Fatal(err)
	}
	if th, err := s.Get(ctx, mid.Post.Slug); err != nil || th.Number != 2 || th.Total != 3 {
		t.Fatalf("restored kuki: %+v %v", th, err)
	}
	if err := s.Restore(ctx, a, ids[1]); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("restore of a live kuki: %v", err)
	}
}

// A kuki on a club track needs an open chapter, on create and on edit.
func TestClubChapters(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, us, markdown.New(""))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: "host", DisplayName: "H"}); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, "UPDATE users SET probation = false")
	c, err := clubs.NewService(pool).Start(ctx, a, clubs.StartInput{Title: "Book", Question: "Why?",
		Chapters: []string{"One", "Two"}, StartsOn: clubs.Today(), PaceDays: 7, TrackName: "Reading"})
	if err != nil {
		t.Fatal(err)
	}
	var track, open, closed string
	if err := pool.QueryRow(ctx, `SELECT m.track_id,
			(SELECT id FROM roadmap_steps WHERE track_id = m.track_id AND position = 1),
			(SELECT id FROM roadmap_steps WHERE track_id = m.track_id AND position = 2)
		FROM club_members m WHERE m.club_id = $1`, c.ID).Scan(&track, &open, &closed); err != nil {
		t.Fatal(err)
	}
	with := func(step string) Content { k := md("on a chapter"); k.StepID = step; return k }

	var ve *apperr.ValidationError
	for _, step := range []string{"", closed} {
		if _, err := s.Create(ctx, a, CreateInput{TrackID: track, Content: with(step)}); !errors.As(err, &ve) || ve.Field != "step" {
			t.Errorf("step %q: %v", step, err)
		}
	}
	p, err := s.Create(ctx, a, CreateInput{TrackID: track, Content: with(open)})
	if err != nil {
		t.Fatalf("open chapter: %v", err)
	}
	for _, step := range []string{"", closed} {
		if _, err := s.Update(ctx, a, p.ID, with(step)); !errors.As(err, &ve) || ve.Field != "step" {
			t.Errorf("edit to step %q: %v", step, err)
		}
	}
	if _, err := s.Update(ctx, a, p.ID, with(open)); err != nil {
		t.Errorf("edit on the open chapter: %v", err)
	}
}
