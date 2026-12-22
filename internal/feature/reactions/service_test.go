package reactions

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/saves"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestSummarize(t *testing.T) {
	got := Summarize(map[string]float32{"insight": 1, "sweet": 2.5, "learned": 1, "curious": 0.3})
	if len(got.Top) != 3 || got.Top[0].ID != "sweet" || got.Top[1].ID != "insight" || got.Top[2].ID != "learned" || got.Text != "Mostly sweet" {
		t.Fatalf("summary: %+v", got)
	}
	if empty := Summarize(map[string]float32{}); empty.Text != "" || len(empty.Top) != 0 {
		t.Fatalf("empty: %+v", empty)
	}
}

func TestReactAndFold(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	s := NewService(pool, users.NewService(pool))
	users := make([]*auth.Actor, 5)
	for i := range users {
		users[i] = &auth.Actor{UserID: fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", i)}
		pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color) VALUES ($1, $2, 'U', 'blue')`,
			users[i].UserID, fmt.Sprintf("user%d", i))
	}
	author := users[0]
	pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 't', 'T')`, author.UserID)
	pool.Exec(ctx, `INSERT INTO posts (id, author_id, track_id) VALUES ('p1', $1, 't1')`, author.UserID)
	folded := func() (f bool) {
		pool.QueryRow(ctx, `SELECT folded FROM posts WHERE id = 'p1'`).Scan(&f)
		return f
	}

	var ve *apperr.ValidationError
	if err := s.React(ctx, author, "p1", "sweet", ""); !errors.As(err, &ve) {
		t.Fatalf("author reacted to own post: %v", err)
	}
	if err := s.React(ctx, users[1], "p1", "slop", "bad"); !errors.As(err, &ve) {
		t.Fatalf("slop without a real reason: %v", err)
	}
	if err := s.React(ctx, users[1], "p1", "nope", ""); !errors.As(err, &ve) {
		t.Fatalf("unknown kind: %v", err)
	}
	if err := s.React(ctx, users[1], "missing", "sweet", ""); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("missing post: %v", err)
	}

	// Two slops out of two reactions, but total weight 2 < 3: not folded yet.
	s.React(ctx, users[1], "p1", "slop", "copied from the docs")
	s.React(ctx, users[2], "p1", "slop", "no actual learning here")
	if folded() {
		t.Fatal("folded below the minimum weight")
	}
	s.React(ctx, users[3], "p1", "slop", "same as above")
	if !folded() {
		t.Fatal("3 of 3 slop should fold")
	}
	// A trusted reader's Sweet outweighs the slop: unfolds.
	pool.Exec(ctx, `UPDATE users SET trust = 2.0 WHERE id = $1`, users[4].UserID)
	s.React(ctx, users[4], "p1", "sweet", "")
	s.React(ctx, users[3], "p1", "insight", "") // changing a reaction replaces it
	if folded() {
		t.Fatal("slop 2 of 5 should not fold")
	}

	sums, err := s.Summaries(ctx, users[4], []string{"p1", "p2"})
	if err != nil {
		t.Fatal(err)
	}
	if got := sums["p1"]; got.Text != "Mostly sweet" || len(got.Top) != 2 || got.Mine == nil || got.Mine.ID != "sweet" {
		t.Fatalf("summary: %+v", got)
	}
	if got := sums["p2"]; got.Text != "" || got.Mine != nil {
		t.Fatalf("no reactions: %+v", got)
	}
	if _, err := s.WhoReacted(ctx, users[1], "p1", 10); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("reader saw who reacted: %v", err)
	}
	who, err := s.WhoReacted(ctx, author, "p1", 10)
	if err != nil {
		t.Fatal(err)
	}
	// users 1-2 slop (hidden), 3 insight, 4 sweet
	if who.Total != 2 || who.Counts["slop"] != 2 || len(who.People) != 2 || who.People[0].Kind != "insight" || who.People[0].Track != "" {
		t.Fatalf("who reacted: %+v", who)
	}
	mine, err := s.MySlopReasons(ctx, author)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 1 || mine[0].PostID != "p1" || len(mine[0].Reasons) != 2 || mine[0].Reasons[0].Text != "copied from the docs" {
		t.Fatalf("my slop reasons: %+v", mine)
	}
	if other, _ := s.MySlopReasons(ctx, users[1]); len(other) != 0 {
		t.Fatalf("a reader saw slop reasons on someone else's kuki: %+v", other)
	}
	if err := s.Remove(ctx, users[4], "p1"); err != nil {
		t.Fatal(err)
	}
	if sums, _ := s.Summaries(ctx, users[4], []string{"p1"}); sums["p1"].Mine != nil || sums["p1"].Text != "Mostly insightful" {
		t.Fatalf("after remove: %+v", sums["p1"])
	}
	if !folded() {
		t.Fatal("slop 2 of 3 after removal should fold again")
	}
}

// One reader can never fold a kuki alone, whatever their trust (RFC 0002, 2.7).
func TestFoldNeedsTwoSlopPeople(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	s := NewService(pool, users.NewService(pool))
	author := "00000000-0000-0000-0000-000000000000"
	pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color) VALUES ($1, 'author', 'A', 'blue')`, author)
	pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 't', 'T')`, author)

	type vote struct {
		trust float32
		kind  string
	}
	cases := []struct {
		name  string
		votes []vote
		fold  bool
	}{
		{"one trusted slop", []vote{{2, "slop"}, {1, "sweet"}}, false},
		{"two trusted slops", []vote{{2, "slop"}, {2, "slop"}}, true},
		{"slop not over half", []vote{{2, "slop"}, {1, "slop"}, {1, "sweet"}, {1, "sweet"}, {1, "sweet"}, {1, "sweet"}}, false},
		{"equal weights", []vote{{1, "slop"}, {1, "slop"}, {1, "sweet"}}, true},
	}
	reader := 0
	for i, c := range cases {
		post := fmt.Sprintf("p%d", i)
		pool.Exec(ctx, `INSERT INTO posts (id, author_id, track_id) VALUES ($1, $2, 't1')`, post, author)
		for _, v := range c.votes {
			reader++
			id := fmt.Sprintf("00000000-0000-0000-0000-%012d", reader)
			pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color, trust) VALUES ($1, $2, 'R', 'blue', $3)`,
				id, fmt.Sprintf("reader%d", reader), v.trust)
			if err := s.React(ctx, &auth.Actor{UserID: id}, post, v.kind, "nothing new in this kuki"); err != nil {
				t.Fatalf("%s: react: %v", c.name, err)
			}
		}
		var folded bool
		pool.QueryRow(ctx, `SELECT folded FROM posts WHERE id = $1`, post).Scan(&folded)
		if folded != c.fold {
			t.Errorf("%s: folded = %v, want %v", c.name, folded, c.fold)
		}
	}
}

// Reactions and saves end the author's probation in the same transaction, once every check passes.
func TestReactEndsProbation(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s, sv := NewService(pool, us), saves.NewService(pool, us)
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", n) }
	for n := 1; n <= 4; n++ {
		pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color, probation) VALUES ($1, $2, 'U', 'blue', $3)`,
			id(n), fmt.Sprintf("user%d", n), n == 1)
	}
	pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 't', 'T')`, id(1))
	pool.Exec(ctx, `INSERT INTO posts (id, author_id, track_id, created_at) VALUES ('p1', $1, 't1', now() - interval '8 days'), ('p2', $1, 't1', now())`, id(1))
	onProbation := func() (p bool) {
		pool.QueryRow(ctx, `SELECT probation FROM users WHERE id = $1`, id(1)).Scan(&p)
		return p
	}

	s.React(ctx, &auth.Actor{UserID: id(2)}, "p1", "sweet", "")
	s.React(ctx, &auth.Actor{UserID: id(3)}, "p2", "learned", "")
	if !onProbation() {
		t.Fatal("ended with two members")
	}
	if err := sv.Set(ctx, &auth.Actor{UserID: id(4)}, "p1", true); err != nil {
		t.Fatal(err)
	}
	if onProbation() {
		t.Fatal("the third member's save should end probation")
	}
}
