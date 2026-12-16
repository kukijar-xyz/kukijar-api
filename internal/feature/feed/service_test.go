package feed

import (
	"context"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/follows"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func TestFeed(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	ps := posts.NewService(pool, us, markdown.New(""))
	fs := follows.NewService(pool)
	s := NewService(pool)

	a := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000a"}
	b := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000b"}
	reader := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000c"}
	for i, x := range []*auth.Actor{a, b, reader} {
		us.Onboard(ctx, x, users.OnboardInput{Handle: "user" + string(rune('a'+i)), DisplayName: "U"})
	}
	pool.Exec(ctx, "UPDATE users SET probation = false")
	aInf, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "Inference"})
	aGo, _ := ts.Create(ctx, a, tracks.CreateInput{Title: "Go"})
	bMath, _ := ts.Create(ctx, b, tracks.CreateInput{Title: "Measure theory", Topics: []string{"Mathematics"}})
	post := func(who *auth.Actor, track, text string) string {
		p, err := ps.Create(ctx, who, posts.CreateInput{TrackID: track, Content: posts.Content{Chunks: []posts.ChunkContent{posts.NewChunk("", text, nil), posts.NewChunk("", "more", nil)}}})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	inf := post(a, aInf.ID, "kv cache")
	post(a, aGo.ID, "channels")
	math := post(b, bMath.ID, "lebesgue")

	if items, _, _ := s.Page(ctx, reader, "", ""); len(items) != 0 {
		t.Fatalf("feed without follows: %d items", len(items))
	}
	fs.Set(ctx, reader, a.UserID, follows.State{Tracks: []string{aInf.ID}})
	fs.Set(ctx, reader, b.UserID, follows.State{All: true})

	items, next, err := s.Page(ctx, reader, "", "")
	if err != nil || next != "" || len(items) != 2 || items[0].Post.ID != math || items[1].Post.ID != inf {
		t.Fatalf("feed: %+v %v", items, err)
	}
	if items[1].FirstHTML != "<p>kv cache</p>\n" || items[1].TrackTitle != "Inference" {
		t.Fatalf("item: %+v", items[1])
	}
	if items, _, _ := s.Page(ctx, reader, aInf.ID, ""); len(items) != 1 || items[0].Post.ID != inf {
		t.Fatalf("track filter: %+v", items)
	}

	pool.Exec(ctx, "INSERT INTO saves (user_id, post_id) VALUES ($1, $2)", reader.UserID, inf)
	if items, _, _ := s.Saved(ctx, reader, ""); len(items) != 1 || items[0].Post.ID != inf {
		t.Fatalf("saved: %+v", items)
	}

	// An all-tracks follow includes tracks started later.
	bNew, _ := ts.Create(ctx, b, tracks.CreateInput{Title: "Topology"})
	post(b, bNew.ID, "open sets")
	if items, _, _ := s.Page(ctx, reader, "", ""); len(items) != 3 {
		t.Fatalf("new track of all-followed author missing: %d items", len(items))
	}

	// The signed-out home shows everyone, by topic, and leaves out authors on probation.
	if items, _, _ := s.Public(ctx, "", ""); len(items) != 4 {
		t.Fatalf("public: %d items", len(items))
	}
	if items, _, _ := s.Public(ctx, "mathematics", ""); len(items) != 1 || items[0].Post.ID != math {
		t.Fatalf("public topic: %+v", items)
	}
	pool.Exec(ctx, "UPDATE users SET probation = true WHERE id = $1", b.UserID)
	if items, _, _ := s.Public(ctx, "", ""); len(items) != 2 {
		t.Fatalf("public with b on probation: %d items", len(items))
	}

	// A deleted kuki leaves the feed, the public home and saved lists; Undo brings it back.
	if err := ps.Delete(ctx, a, inf); err != nil {
		t.Fatal(err)
	}
	if items, _, _ := s.Page(ctx, reader, aInf.ID, ""); len(items) != 0 {
		t.Fatalf("deleted kuki in feed: %+v", items)
	}
	if items, _, _ := s.Public(ctx, "", ""); len(items) != 1 {
		t.Fatalf("deleted kuki on public home: %d items", len(items))
	}
	if items, _, _ := s.Saved(ctx, reader, ""); len(items) != 0 {
		t.Fatalf("deleted kuki in saved: %+v", items)
	}
	if err := ps.Restore(ctx, a, inf); err != nil {
		t.Fatal(err)
	}
	if items, _, _ := s.Saved(ctx, reader, ""); len(items) != 1 {
		t.Fatalf("restored kuki not saved: %+v", items)
	}
}
