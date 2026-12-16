package users

import (
	"context"
	"fmt"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestProbation(t *testing.T) {
	pool := dbtest.Pool(t)
	s := NewService(pool)
	ctx := context.Background()
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-0000000000%02d", n) }
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	sweep := func() int {
		t.Helper()
		n, err := s.EndProbations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	state := func(uid string) (probation bool, invites int, ended bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT probation, invites_left, probation_ended_at IS NOT NULL FROM users WHERE id = $1`, uid).
			Scan(&probation, &invites, &ended); err != nil {
			t.Fatal(err)
		}
		return
	}

	// 1 a member who never reacts, 2 newcomer, 3-6 established members, 7 a member on probation, 8 a member with low trust, 9 slow poster
	for n := 1; n <= 9; n++ {
		exec(`INSERT INTO users (id, handle, display_name, color, probation) VALUES ($1, $2, 'X', 'teal', false)`, id(n), fmt.Sprint("user", n))
	}
	exec(`UPDATE users SET probation = true WHERE id IN ($1, $2)`, id(2), id(9))
	exec(`UPDATE users SET probation = true WHERE id = $1`, id(7))
	exec(`UPDATE users SET trust = 0.7 WHERE id = $1`, id(8))

	p, err := s.Probation(ctx, id(2))
	if err != nil || p != (Probation{DaysLeft: 7, SlowDaysLeft: 30}) || p.Passed() {
		t.Fatalf("no kukis yet: %+v %v", p, err)
	}

	exec(`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t', $1, 't', 'T'), ('t9', $2, 't', 'T')`, id(2), id(9))
	exec(`INSERT INTO posts (id, author_id, track_id, created_at) VALUES ('a', $1, 't', now() - interval '3 days'), ('b', $1, 't', now())`, id(2))

	// The author, a member on probation, a low-trust member and Slop don't count; 3 real members on one kuki aren't enough.
	exec(`INSERT INTO reactions (user_id, post_id, kind, weight) VALUES ($1, 'a', 'insight', 1), ($2, 'a', 'sweet', 1), ($3, 'a', 'dope', 1),
		($4, 'a', 'sweet', 1), ($5, 'b', 'sweet', 1), ($6, 'b', 'sweet', 1)`, id(2), id(7), id(8), id(3), id(4), id(5))
	exec(`INSERT INTO reactions (user_id, post_id, kind, slop_reason, weight) VALUES ($1, 'b', 'slop', 'filler text', 1)`, id(6))
	if p, _ = s.Probation(ctx, id(2)); p.People != 3 || p.Posts != 2 || p.Passed() {
		t.Fatalf("only 3, 4 and 5 count, and it's day 3: %+v", p)
	}
	exec(`DELETE FROM reactions WHERE post_id = 'b' AND kind <> 'slop'`)
	exec(`INSERT INTO saves (user_id, post_id) VALUES ($1, 'a'), ($2, 'a')`, id(4), id(5)) // a save counts like a reaction
	exec(`UPDATE posts SET created_at = created_at - interval '5 days' WHERE author_id = $1`, id(2))
	if p, _ = s.Probation(ctx, id(2)); p.People != 3 || p.Posts != 1 || !p.WeekOK() || p.Passed() {
		t.Fatalf("3 members on one kuki: the kukis check fails: %+v", p)
	}
	if sweep() != 0 {
		t.Fatal("passed with signals on one kuki")
	}

	// A save on the second kuki meets every check, but a folded kuki still blocks.
	exec(`INSERT INTO saves (user_id, post_id) VALUES ($1, 'b')`, id(6))
	exec(`UPDATE posts SET folded = true WHERE id = 'b'`)
	if sweep() != 0 {
		t.Fatal("passed with a folded kuki")
	}
	exec(`UPDATE posts SET folded = false WHERE id = 'b'`)
	if n := sweep(); n != 1 {
		t.Fatalf("unfolded: should pass, ended %d", n)
	}
	if on, invites, ended := state(id(2)); on || invites != 2 || !ended {
		t.Fatalf("after passing: probation=%v invites=%d ended=%v", on, invites, ended)
	}

	// Never reverts, and never grants invites twice.
	exec(`DELETE FROM reactions WHERE post_id IN ('a', 'b')`)
	exec(`UPDATE posts SET folded = true WHERE id = 'a'`)
	if n := sweep(); n != 0 {
		t.Fatalf("swept a full member: %d", n)
	}
	if on, invites, _ := state(id(2)); on || invites != 2 {
		t.Fatalf("reverted: probation=%v invites=%d", on, invites)
	}

	// Slow route: 5 kukis over 30 days, no reactions, nothing folded.
	exec(`INSERT INTO posts (id, author_id, track_id, created_at)
		SELECT 's' || g, $1, 't9', now() - (g || ' days')::interval FROM generate_series(1, 4) g`, id(9))
	exec(`INSERT INTO posts (id, author_id, track_id, created_at) VALUES ('s0', $1, 't9', now() - interval '31 days')`, id(9))
	if p, _ = s.Probation(ctx, id(9)); p.SlowPosts != 5 || p.SlowDaysLeft != 0 || !p.Passed() {
		t.Fatalf("slow route: %+v", p)
	}
	if n := sweep(); n != 1 {
		t.Fatalf("slow route: ended %d", n)
	}
}
