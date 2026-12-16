package follows

import (
	"context"
	"errors"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestFollows(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	ts := tracks.NewService(pool, us)
	s := NewService(pool)
	author := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000a"}
	sel := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000b"} // follows selected tracks
	all := &auth.Actor{UserID: "00000000-0000-0000-0000-00000000000c"} // follows everything
	for i, a := range []*auth.Actor{author, sel, all} {
		us.Onboard(ctx, a, users.OnboardInput{Handle: "user" + string(rune('a'+i)), DisplayName: "U"})
	}
	inf, _ := ts.Create(ctx, author, tracks.CreateInput{Title: "Inference"})
	ddia, _ := ts.Create(ctx, author, tracks.CreateInput{Title: "DDIA"})

	if err := s.Set(ctx, author, author.UserID, State{All: true}); err == nil {
		t.Fatal("followed self")
	}
	if err := s.Set(ctx, sel, author.UserID, State{Tracks: []string{"not-theirs"}}); err == nil {
		t.Fatal("followed a track the author doesn't own")
	}
	if err := s.Set(ctx, sel, author.UserID, State{Tracks: []string{inf.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, all, author.UserID, State{All: true}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Of(ctx, sel, author.UserID); st.All || !st.Follows(inf.ID) || st.Follows(ddia.ID) {
		t.Fatalf("selected state: %+v", st)
	}

	// Only the owner sees who follows a track.
	if _, err := s.TrackFollowers(ctx, sel, author.UserID, inf.ID, 20); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("a follower saw the list: %v", err)
	}
	if f, err := s.TrackFollowers(ctx, author, author.UserID, inf.ID, 20); err != nil || f.Total != 2 || f.AllTracks != 1 || len(f.People) != 2 {
		t.Fatalf("inference followers: %+v %v", f, err)
	}
	if f, _ := s.TrackFollowers(ctx, author, author.UserID, ddia.ID, 20); f.Total != 1 || len(f.People) != 1 || !f.People[0].AllTracks {
		t.Fatalf("ddia followers: %+v", f)
	}

	// A new track: the selective follower is asked, the all-tracks follower already gets it.
	cuda, _ := ts.Create(ctx, author, tracks.CreateInput{Title: "CUDA"})
	if p, _ := s.Prompts(ctx, sel); len(p) != 1 || p[0].ID != cuda.ID {
		t.Fatalf("selective follower prompts: %+v", p)
	}
	if p, _ := s.Prompts(ctx, all); len(p) != 0 {
		t.Fatalf("all-tracks follower prompted: %+v", p)
	}
	if f, _ := s.Followed(ctx, all); len(f) != 3 {
		t.Fatalf("all-tracks follower sees %d tracks, want 3", len(f))
	}
	if err := s.AnswerPrompt(ctx, sel, cuda.ID, true); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Prompts(ctx, sel); len(p) != 0 {
		t.Fatalf("prompt not cleared: %+v", p)
	}
	if st, _ := s.Of(ctx, sel, author.UserID); !st.Follows(cuda.ID) {
		t.Fatalf("Add track didn't follow: %+v", st)
	}

	// Unfollowing one track of an all-tracks follow keeps the others.
	if err := s.Toggle(ctx, all, ddia.ID, false); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Of(ctx, all, author.UserID); st.All || st.Follows(ddia.ID) || !st.Follows(inf.ID) || !st.Follows(cuda.ID) {
		t.Fatalf("after unfollow: %+v", st)
	}
	if err := s.Toggle(ctx, all, "nope", true); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("missing track: %v", err)
	}
	notices := func(who *auth.Actor) (n int) {
		pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE recipient_id = $1 AND kind = 'follow' AND $2::uuid = ANY(actor_ids)`,
			author.UserID, who.UserID).Scan(&n)
		return n
	}
	if n := notices(sel); n == 0 {
		t.Fatal("follow didn't notify")
	}
	if n := notices(all); n != 1 {
		t.Fatalf("narrowing an all-tracks follow dropped its notice: %d", n)
	}
	if err := s.Set(ctx, sel, author.UserID, State{}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Of(ctx, sel, author.UserID); st.Any() {
		t.Fatalf("unfollow all: %+v", st)
	}
	if n := notices(sel); n != 0 {
		t.Fatalf("unfollow left %d follow notices", n)
	}
	var empty int
	pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = 'follow' AND actor_ids = '{}'`).Scan(&empty)
	if empty != 0 {
		t.Fatalf("%d empty follow notices left", empty)
	}
}
