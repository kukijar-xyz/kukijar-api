package comments

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

type fixture struct {
	pool             *pgxpool.Pool
	s                *Service
	ps               *posts.Service
	kukiAuthor, a, b *auth.Actor
	post             string
}

// setup makes three people (the kuki's author, a and b) and one kuki.
func setup(t *testing.T) fixture {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ps := posts.NewService(pool, us, markdown.New(storage.PublicPrefix))
	f := fixture{pool: pool, s: NewService(pool, ps), ps: ps}
	for i, x := range []**auth.Actor{&f.kukiAuthor, &f.a, &f.b} {
		*x = &auth.Actor{UserID: fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", i+1)}
		if _, err := us.Onboard(ctx, *x, users.OnboardInput{Handle: []string{"writer", "ana", "bo_b"}[i], DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
	}
	pool.Exec(ctx, "UPDATE users SET probation = false WHERE id = $1", f.kukiAuthor.UserID) // a and b stay on probation: they may comment
	tr, err := tracks.NewService(pool, us).Create(ctx, f.kukiAuthor, tracks.CreateInput{Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ps.Create(ctx, f.kukiAuthor, posts.CreateInput{TrackID: tr.ID, Content: posts.Content{Chunks: []posts.ChunkContent{text("kuki")}}})
	if err != nil {
		t.Fatal(err)
	}
	f.post = p.ID
	return f
}

func text(s string, blocks ...posts.Block) posts.ChunkContent { return posts.NewChunk("", s, blocks) }

func (f fixture) picture(t *testing.T, owner *auth.Actor, id string) posts.Block {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), "INSERT INTO post_images (id, owner_id, storage_path, width, height) VALUES ($1, $2, $3, 1, 1)",
		id, owner.UserID, owner.UserID+"/"+id+".png"); err != nil {
		t.Fatal(err)
	}
	return posts.Block{Type: "picture", ImageID: id, Alt: "a photo"}
}

func (f fixture) write(t *testing.T, who *auth.Actor, parent *string, s string) Comment {
	t.Helper()
	c, err := f.s.Create(context.Background(), who, f.post, parent, text(s))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func invalid(err error) bool {
	var ve *apperr.ValidationError
	return errors.As(err, &ve)
}

func TestContent(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	other := f.picture(t, f.b, "THEIRS")
	bad := map[string]posts.ChunkContent{
		"empty":         text("  "),
		"only a name":   text("@ana "),
		"two names":     text("@ana @bo_b"),
		"quote":         text("x", posts.Block{Type: "quote", Text: "q"}),
		"diagram":       text("x", posts.Block{Type: "diagram", Text: "graph TD"}),
		"two pictures":  text("x", f.picture(t, f.a, "P1"), f.picture(t, f.a, "P2")),
		"not yours":     text("x", other),
		"no alt":        text("x", posts.Block{Type: "picture", ImageID: "P1"}),
		"long alt":      text("x", posts.Block{Type: "picture", ImageID: "P1", Alt: strings.Repeat("a", 301)}),
		"1,001 visible": text(strings.Repeat("é", 1001)),
		"unknown type":  text("x", posts.Block{Type: "video"}),
	}
	for name, c := range bad {
		if _, err := f.s.Create(ctx, f.a, f.post, nil, c); !invalid(err) {
			t.Errorf("%s: want 422, got %v", name, err)
		}
	}
	// Formatting and link addresses are free, as in a kuki chunk.
	long := "**" + strings.Repeat("x", 980) + "** [link](https://example.com/" + strings.Repeat("y", 50) + ")"
	good := text(long, posts.Block{Type: "code", Text: "x := 1"}, posts.Block{Type: "formula", Tex: "x"})
	if _, err := f.s.Create(ctx, f.a, f.post, nil, good); err != nil {
		t.Fatalf("1,000 characters with formatting: %v", err)
	}
	if _, err := f.s.Create(ctx, f.a, f.post, nil, text("@ana thanks")); err != nil {
		t.Fatalf("a name and text: %v", err)
	}
	if _, err := f.s.Create(ctx, nil, f.post, nil, text("hi")); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}
}

func TestMentions(t *testing.T) {
	f := setup(t)
	c := f.write(t, f.b, nil, "@Ana and @nobody_here, see `@writer` and $@bo_b$ or mail x@writer.com")
	if !slices.Equal(c.Mentions, []string{"ana"}) {
		t.Fatalf("mentions: %v", c.Mentions)
	}
}

func TestLevelsAndPermissions(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	top := f.write(t, f.a, nil, "first")
	reply := f.write(t, f.b, &top.ID, "a reply")
	if _, err := f.s.Create(ctx, f.a, f.post, &reply.ID, text("deeper")); !invalid(err) {
		t.Fatalf("reply to a reply: %v", err)
	}

	// Another kuki's comment can't be a parent.
	var track string
	f.pool.QueryRow(ctx, "SELECT track_id FROM posts WHERE id = $1", f.post).Scan(&track)
	p2, err := f.ps.Create(ctx, f.kukiAuthor, posts.CreateInput{TrackID: track, Content: posts.Content{Chunks: []posts.ChunkContent{text("two")}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Create(ctx, f.a, p2.ID, &top.ID, text("x")); !invalid(err) {
		t.Fatalf("parent on another kuki: %v", err)
	}

	// What each viewer may do.
	for who, want := range map[*auth.Actor][]string{f.a: {"edit", "delete"}, f.kukiAuthor: {"remove"}, f.b: {}, nil: {}} {
		c, err := f.s.one(ctx, who, top.ID)
		if err != nil || !slices.Equal(c.Actions, want) || (c.Content != nil) != (who == f.a) {
			t.Errorf("actions for %v: %v %v", who, c.Actions, err)
		}
	}

	if _, err := f.s.Edit(ctx, f.b, top.ID, text("mine now")); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("edit by somebody else: %v", err)
	}
	edited, err := f.s.Edit(ctx, f.a, top.ID, text("first, fixed"))
	if err != nil || !edited.Edited || !strings.Contains(edited.HTML, "fixed") {
		t.Fatalf("edit: %+v %v", edited, err)
	}
	if err := f.s.Delete(ctx, f.b, top.ID); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("delete by a stranger: %v", err)
	}

	// The kuki's author removes; the comment has a reply, so a placeholder stays.
	if err := f.s.Delete(ctx, f.kukiAuthor, top.ID); err != nil {
		t.Fatal(err)
	}
	ph, err := f.s.one(ctx, f.a, top.ID)
	if err != nil || ph.State != "removed" || ph.Author != nil || ph.HTML != "" || len(ph.Actions) != 0 {
		t.Fatalf("placeholder: %+v %v", ph, err)
	}
	var content *string
	f.pool.QueryRow(ctx, "SELECT content::text FROM comments WHERE id = $1", top.ID).Scan(&content)
	if content != nil {
		t.Fatal("placeholder kept its content")
	}
	if _, err := f.s.Edit(ctx, f.a, top.ID, text("back")); !invalid(err) {
		t.Fatalf("edit of a placeholder: %v", err)
	}
	if err := f.s.Delete(ctx, f.a, top.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("delete of a placeholder: %v", err)
	}
	// A placeholder can still be replied to; its last reply going takes it along.
	r2 := f.write(t, f.a, &top.ID, "still here")
	for _, r := range []Comment{reply, r2} {
		if err := f.s.Delete(ctx, &auth.Actor{UserID: r.Author.ID}, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	f.pool.QueryRow(ctx, "SELECT count(*) FROM comments").Scan(&n)
	if n != 0 {
		t.Fatalf("%d comments left, want 0", n)
	}

	// The kuki's author deleting their own comment is a delete; with no replies the row goes.
	own := f.write(t, f.kukiAuthor, nil, "thanks all")
	if !own.KukiAuthor {
		t.Fatal("no Author badge")
	}
	with := f.write(t, f.kukiAuthor, nil, "with a reply")
	f.write(t, f.a, &with.ID, "r")
	for _, id := range []string{own.ID, with.ID} {
		if err := f.s.Delete(ctx, f.kukiAuthor, id); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := f.s.one(ctx, nil, with.ID); c.State != "deleted" {
		t.Fatalf("own comment with replies: %q, want deleted", c.State)
	}
}

func TestDeleteAllBy(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	top := f.write(t, f.a, nil, "mine")
	f.write(t, f.b, &top.ID, "theirs")
	lone := f.write(t, f.b, nil, "lone")
	f.write(t, f.a, &lone.ID, "my reply")
	err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if err := f.s.DeleteAllBy(ctx, tx, f.a.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM users WHERE id = $1", f.a.UserID)
		return err
	})
	if err != nil {
		t.Fatalf("account delete after DeleteAllBy: %v", err)
	}
	if c, _ := f.s.one(ctx, nil, top.ID); c.State != "deleted" {
		t.Fatalf("comment with a reply: %q", c.State)
	}
	if c, err := f.s.one(ctx, nil, lone.ID); err != nil || c.State != "live" {
		t.Fatalf("b's comment: %+v %v", c, err)
	}
}

type store map[string]bool

func (s store) Delete(_ context.Context, path string) error { delete(s, path); return nil }

func TestPictures(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	files := store{}
	ms := media.NewService(f.pool, files, users.NewService(f.pool))
	pic := f.picture(t, f.a, "PIC1")
	files[f.a.UserID+"/PIC1.png"] = true
	c, err := f.s.Create(ctx, f.a, f.post, nil, text("look", pic))
	if err != nil || !strings.Contains(c.HTML, "<img ") || c.ImageURLs["PIC1"] == "" {
		t.Fatalf("picture: %+v %v", c, err)
	}
	if _, err := f.s.Create(ctx, f.a, f.post, nil, text("again", pic)); !invalid(err) {
		t.Fatalf("a picture used twice: %v", err)
	}
	// Editing with the same picture keeps it.
	if _, err := f.s.Edit(ctx, f.a, c.ID, text("look again", pic)); err != nil {
		t.Fatal(err)
	}
	f.pool.Exec(ctx, "UPDATE post_images SET created_at = now() - interval '8 days'")
	if n, err := ms.PruneImages(ctx); err != nil || n != 0 {
		t.Fatalf("pruned a live comment's picture: %d %v", n, err)
	}
	// Swapping the picture unlinks the old one; the prune deletes it.
	if _, err := f.s.Edit(ctx, f.a, c.ID, text("new", f.picture(t, f.a, "PIC2"))); err != nil {
		t.Fatal(err)
	}
	f.pool.Exec(ctx, "UPDATE post_images SET created_at = now() - interval '8 days'")
	if n, err := ms.PruneImages(ctx); err != nil || n != 1 || files[f.a.UserID+"/PIC1.png"] {
		t.Fatalf("prune after swap: %d %v", n, err)
	}
	if err := f.s.Delete(ctx, f.a, c.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := ms.PruneImages(ctx); err != nil || n != 1 {
		t.Fatalf("prune after delete: %d %v", n, err)
	}
}

func TestKukiState(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	c := f.write(t, f.a, nil, "hello")
	f.pool.Exec(ctx, "UPDATE posts SET folded = true")
	if _, err := f.s.Create(ctx, f.b, f.post, nil, text("folded is fine")); err != nil {
		t.Fatalf("comment on a folded kuki: %v", err)
	}
	if err := f.ps.Delete(ctx, f.kukiAuthor, f.post); err != nil {
		t.Fatal(err)
	}
	notFound := func(what string, err error) {
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Errorf("%s on a deleted kuki: %v", what, err)
		}
	}
	_, err := f.s.List(ctx, nil, f.post, "")
	notFound("list", err)
	_, err = f.s.Create(ctx, f.a, f.post, nil, text("x"))
	notFound("create", err)
	_, err = f.s.Edit(ctx, f.a, c.ID, text("x"))
	notFound("edit", err)
	notFound("delete", f.s.Delete(ctx, f.a, c.ID))
	_, err = f.s.Replies(ctx, nil, c.ID, "")
	notFound("replies", err)

	if err := f.ps.Restore(ctx, f.kukiAuthor, f.post); err != nil {
		t.Fatal(err)
	}
	if p, err := f.s.List(ctx, nil, f.post, ""); err != nil || len(p.Items) != 2 {
		t.Fatalf("after restore: %d %v", len(p.Items), err)
	}
}

func TestPaging(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var tops []Comment
	for i := range 21 {
		tops = append(tops, f.write(t, f.a, nil, fmt.Sprintf("c%d", i)))
	}
	var replies []Comment
	for i := range 3 {
		replies = append(replies, f.write(t, f.b, &tops[0].ID, fmt.Sprintf("r%d", i)))
	}
	p, err := f.s.List(ctx, nil, f.post, "")
	if err != nil || len(p.Items) != 20 || p.Next != tops[19].ID || p.Items[0].ID != tops[0].ID {
		t.Fatalf("page 1: %d %q %v", len(p.Items), p.Next, err)
	}
	first := p.Items[0]
	if !first.Earlier || len(first.Replies) != 2 || first.Replies[0].ID != replies[1].ID || first.Replies[1].ID != replies[2].ID {
		t.Fatalf("last 2 replies: %+v", first.Replies)
	}
	if p, err = f.s.List(ctx, nil, f.post, p.Next); err != nil || len(p.Items) != 1 || p.Next != "" || p.Items[0].Earlier {
		t.Fatalf("page 2: %+v %v", p, err)
	}

	r, err := f.s.Replies(ctx, nil, tops[0].ID, replies[1].ID)
	if err != nil || len(r.Items) != 1 || r.Items[0].ID != replies[0].ID || r.Next != "" {
		t.Fatalf("earlier replies: %+v %v", r, err)
	}
	if _, err := f.s.Replies(ctx, nil, replies[0].ID, ""); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("replies of a reply: %v", err)
	}

	l, err := f.s.Linked(ctx, nil, f.post, tops[0].ID)
	if err != nil || l == nil || len(l.Replies) != 2 || !l.Earlier {
		t.Fatalf("linked comment: %+v %v", l, err)
	}
	l, err = f.s.Linked(ctx, nil, f.post, replies[0].ID) // an old reply: the replies start at it
	if err != nil || l == nil || l.ID != tops[0].ID || len(l.Replies) != 3 || l.Replies[0].ID != replies[0].ID || l.Earlier {
		t.Fatalf("linked old reply: %+v %v", l, err)
	}
	if l, err := f.s.Linked(ctx, nil, f.post, "GONE"); l != nil || err != nil {
		t.Fatalf("linked missing: %+v %v", l, err)
	}
}

func TestReactions(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	top := f.write(t, f.a, nil, "react to me")
	f.write(t, f.b, &top.ID, "a reply")

	var trustBefore, trustAfter string
	trust := func(out *string) {
		f.pool.QueryRow(ctx, "SELECT string_agg(trust::text || probation::text, ',' ORDER BY id) FROM users").Scan(out)
	}
	trust(&trustBefore)
	var notesBefore, notes int
	f.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&notesBefore)

	if _, err := f.s.React(ctx, f.b, top.ID, "slop"); !invalid(err) {
		t.Fatalf("slop on a comment: %v", err)
	}
	if _, err := f.s.React(ctx, nil, top.ID, "sweet"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}
	if _, err := f.s.React(ctx, f.b, top.ID, "sweet"); err != nil {
		t.Fatal(err)
	}
	sum, err := f.s.React(ctx, f.b, top.ID, "insight") // replaces sweet
	if err != nil || len(sum.Top) != 1 || sum.Top[0].ID != "insight" || sum.Mine == nil || sum.Mine.ID != "insight" {
		t.Fatalf("second reaction: %+v %v", sum, err)
	}
	f.s.React(ctx, f.kukiAuthor, top.ID, "insight")
	f.s.React(ctx, f.a, top.ID, "learned")
	if c, _ := f.s.one(ctx, nil, top.ID); c.Reactions.Text != "Mostly insightful" || c.Reactions.Mine != nil {
		t.Fatalf("summary signed out: %+v", c.Reactions)
	}
	if sum, err := f.s.Unreact(ctx, f.b, top.ID); err != nil || sum.Mine != nil {
		t.Fatalf("unreact: %+v %v", sum, err)
	}
	if _, err := f.s.Unreact(ctx, f.b, top.ID); err != nil {
		t.Fatalf("unreact twice: %v", err)
	}

	trust(&trustAfter)
	f.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&notes)
	if trustBefore != trustAfter || notes != notesBefore {
		t.Fatalf("comment reactions changed trust (%s → %s) or notified (%d → %d)", trustBefore, trustAfter, notesBefore, notes)
	}

	// A placeholder loses its reactions and takes no new ones.
	if err := f.s.Delete(ctx, f.a, top.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := f.s.one(ctx, nil, top.ID); len(c.Reactions.Top) != 0 {
		t.Fatalf("placeholder kept reactions: %+v", c.Reactions)
	}
	if _, err := f.s.React(ctx, f.b, top.ID, "sweet"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("react to a placeholder: %v", err)
	}
}
