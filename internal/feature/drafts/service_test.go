package drafts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/oklog/ulid/v2"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func text(s string) json.RawMessage {
	b, _ := json.Marshal(posts.Content{V: 1, Chunks: []posts.ChunkContent{posts.NewChunk("c1", s, nil)}})
	return b
}

func TestDrafts(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	ps := posts.NewService(pool, us, markdown.New("/media/"))
	s := NewService(pool, us, ps)

	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}
	for i, x := range []*auth.Actor{a, b} {
		if _, err := us.Onboard(ctx, x, users.OnboardInput{Handle: fmt.Sprintf("user%d", i), DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
	}
	stranger := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000009"} // signed in, no profile yet
	if _, _, _, err := s.Create(ctx, stranger, Input{Content: text("hi")}); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("someone without a profile started a draft: %v", err)
	}
	pool.Exec(ctx, "UPDATE users SET probation = false")
	tr, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "Inference"})
	save := func(x *auth.Actor, id string, base int, track *string, md string) (int, error) {
		rev, _, err := s.Save(ctx, x, id, SaveInput{BaseRevision: base, Input: Input{TrackID: track, Content: text(md)}})
		return rev, err
	}
	create := func(x *auth.Actor, track *string, md string) string {
		t.Helper()
		id, rev, _, err := s.Create(ctx, x, Input{TrackID: track, Content: text(md)})
		if err != nil || rev != 1 || len(id) != 26 {
			t.Fatalf("create: %q %d %v", id, rev, err)
		}
		return id
	}

	// Saving an id the server never made is not found: saves don't create.
	if _, err := save(a, ulid.Make().String(), 0, nil, "made up id"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("save of an unknown id: %v", err)
	}

	// Create, save, repeat, conflict.
	id := create(a, &tr.ID, "first")
	if rev, err := save(a, id, 1, &tr.ID, "second"); err != nil || rev != 2 {
		t.Fatalf("save: %d %v", rev, err)
	}
	if rev, err := save(a, id, 1, &tr.ID, "second"); err != nil || rev != 2 {
		t.Fatalf("repeated save: %d %v", rev, err)
	}
	if _, err := save(a, id, 1, &tr.ID, "other device"); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := s.Get(ctx, b, id); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("someone else's draft: %v", err)
	}
	if _, err := save(b, id, 2, nil, "mine now"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("someone else saved: %v", err)
	}
	list, _ := s.List(ctx, a)
	if len(list) != 1 || list[0].Title != "second" || list[0].Track != "Inference" || list[0].Chunks != 1 {
		t.Fatalf("list: %+v", list)
	}

	// Trash and undo.
	if err := s.Trash(ctx, a, id); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(ctx, a); len(list) != 0 {
		t.Fatalf("trashed draft listed")
	}
	if err := s.Restore(ctx, a, id); err != nil {
		t.Fatal(err)
	}

	// Discard is for good.
	if err := s.Discard(ctx, a, id); err != nil {
		t.Fatal(err)
	}
	if _, err := save(a, id, 2, nil, "late save"); !errors.Is(err, apperr.ErrGone) {
		t.Fatalf("save after discard: %v", err)
	}
	if err := s.Discard(ctx, b, create(a, nil, "not b's")); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("someone else discarded: %v", err)
	}

	// Someone else's track is dropped when starting a draft.
	tb, _ := ts.Create(ctx, b, tracks.CreateInput{Title: "B"})
	if v, _ := s.Get(ctx, a, create(a, &tb.ID, "on b's track")); v.TrackID != nil {
		t.Fatalf("draft on someone else's track: %v", *v.TrackID)
	}

	// Posting publishes at once and uses a place; a second post of the same draft is a conflict.
	d1 := create(a, &tr.ID, "To post")
	if _, err := s.Post(ctx, a, d1, 0); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("post with old revision: %v", err)
	}
	postID, err := s.Post(ctx, a, d1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Post(ctx, a, d1, 1); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("second post of one draft: %v", err)
	}
	var n int
	pool.QueryRow(ctx, "SELECT count(*) FROM posts WHERE author_id = $1", a.UserID).Scan(&n)
	if n != 1 || postID == "" {
		t.Fatalf("%d posts from one draft, id %q", n, postID)
	}
	if v, _ := s.Get(ctx, a, d1); v.Status != "posted" || v.PostID == nil || *v.PostID != postID {
		t.Fatalf("posted draft: %+v", v)
	}
	if _, err := save(a, d1, 1, nil, "edit after posting"); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("save after posting: %v", err)
	}
	if left, _, _ := ps.Allowance(ctx, a); left != 2 {
		t.Fatalf("published post not counted once: %d left", left)
	}

	// Two tabs with one place left: only one posts.
	pool.Exec(ctx, "UPDATE users SET probation = true WHERE id = $1", b.UserID)
	x, y := create(b, &tb.ID, "x"), create(b, &tb.ID, "y")
	errs := make(chan error, 2)
	for _, id := range []string{x, y} {
		go func() { _, err := s.Post(ctx, b, id, 1); errs <- err }()
	}
	e1, e2 := <-errs, <-errs
	if (e1 == nil) == (e2 == nil) || !(errors.Is(e1, apperr.ErrRateLimited) || errors.Is(e2, apperr.ErrRateLimited)) {
		t.Fatalf("two tabs: %v / %v", e1, e2)
	}

	// A draft that fails to publish stays editing, and nothing is posted.
	var ve *apperr.ValidationError
	d2 := create(a, &tr.ID, "ok")
	pool.Exec(ctx, "UPDATE drafts SET content = $2 WHERE id = $1", d2, []byte(`{"v":1,"chunks":[{"id":"c1","blocks":[{"type":"text","md":" "}]}]}`))
	if _, err := s.Post(ctx, a, d2, 1); !errors.As(err, &ve) {
		t.Fatalf("posted an empty kuki: %v", err)
	}
	if v, _ := s.Get(ctx, a, d2); v.Status != "editing" {
		t.Fatalf("failed publish: %+v", v)
	}
	nt := create(a, nil, "no track")
	if _, err := s.Post(ctx, a, nt, 1); !errors.As(err, &ve) {
		t.Fatalf("posted without a track: %v", err)
	}

	// Starting draft 101 is refused; saving one of the 100 still works.
	var live int
	pool.QueryRow(ctx, "SELECT count(*) FROM drafts WHERE author_id = $1 AND deleted_at IS NULL AND status = 'editing'", b.UserID).Scan(&live)
	var last string
	for range MaxDrafts - live {
		last = create(b, nil, "filler")
	}
	if _, _, _, err := s.Create(ctx, b, Input{Content: text("one too many")}); !errors.Is(err, ErrFull) {
		t.Fatalf("draft 101: %v", err)
	}
	if _, err := save(b, last, 1, nil, "still saves"); err != nil {
		t.Fatalf("save at the limit: %v", err)
	}

	// Cleanup: old trash goes, fresh drafts stay.
	s.Trash(ctx, a, nt)
	pool.Exec(ctx, "UPDATE drafts SET deleted_at = now() - interval '25 hours' WHERE id = $1", nt)
	if n, err := s.Cleanup(ctx); err != nil || n != 1 {
		t.Fatalf("cleanup removed %d: %v", n, err)
	}

	// Untouched for a day: only drafts with nothing in them go.
	kept := map[string]string{
		"blocks text":    `{"v":1,"chunks":[{"id":"c1","blocks":[{"type":"text","md":"hello"}]}]}`,
		"blocks picture": `{"v":1,"chunks":[{"id":"c1","blocks":[{"type":"picture","image_id":"X"}]}]}`,
	}
	gone := map[string]string{
		"blocks empty": `{"v":1,"chunks":[{"id":"c1","blocks":[{"type":"text","md":"  "}]}]}`,
		"no blocks":    `{"v":1,"chunks":[{"id":"c1","blocks":[]}]}`,
	}
	ids := map[string]string{}
	for name, js := range kept {
		ids[name] = ulid.Make().String()
		pool.Exec(ctx, "INSERT INTO drafts (id, author_id, content, updated_at) VALUES ($1, $2, $3, now() - interval '25 hours')", ids[name], a.UserID, []byte(js))
	}
	for name, js := range gone {
		ids[name] = ulid.Make().String()
		pool.Exec(ctx, "INSERT INTO drafts (id, author_id, content, updated_at) VALUES ($1, $2, $3, now() - interval '25 hours')", ids[name], a.UserID, []byte(js))
	}
	s.Cleanup(ctx)
	for name := range kept {
		var n int
		pool.QueryRow(ctx, "SELECT count(*) FROM drafts WHERE id = $1", ids[name]).Scan(&n)
		if n != 1 {
			t.Errorf("cleanup deleted %s", name)
		}
	}
	for name := range gone {
		var n int
		pool.QueryRow(ctx, "SELECT count(*) FROM drafts WHERE id = $1", ids[name]).Scan(&n)
		if n != 0 {
			t.Errorf("cleanup kept %s", name)
		}
	}
}

func TestSummary(t *testing.T) {
	c := posts.Content{Chunks: []posts.ChunkContent{
		posts.NewChunk("", " ", nil),
		posts.NewChunk("", "", []posts.Block{{Type: "picture", ImageID: "X"}}),
		posts.NewChunk("", "- **Bold** start\nsecond", nil),
	}}
	if title, n := summary(c); title != "Picture" || n != 2 {
		t.Fatalf("%q %d", title, n)
	}
	if p := preview(c, "Picture"); p != "Bold start second" {
		t.Fatalf("preview %q", p)
	}
	c.Chunks = c.Chunks[2:] // the title is the first line now
	if p := preview(c, "Bold start"); p != "second" {
		t.Fatalf("preview without the title line %q", p)
	}
}
