package notifications

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestNotify(t *testing.T) {
	pool := dbtest.Pool(t)
	s := NewService(pool)
	ctx := context.Background()
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-0000000000%02d", n) }
	for n := 1; n <= 5; n++ {
		if _, err := pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color) VALUES ($1, $2, $3, 'teal')`, id(n), fmt.Sprint("user", n), fmt.Sprint("User ", n)); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{`UPDATE users SET notifications_seen_at = now() - interval '1 minute'`,
		`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t', '` + id(1) + `', 't', 'T')`,
		`INSERT INTO posts (id, author_id, track_id) VALUES ('p', '` + id(1) + `', 't')`,
		`INSERT INTO chunks (post_id, position, body_md, body_html) VALUES ('p', 1, 'Hello', '<p>Hello</p>')`} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	notify := func(e Event) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Notify(ctx, tx, e) }); err != nil {
			t.Fatal(err)
		}
	}
	me := &auth.Actor{UserID: id(1)}
	list := func() []Item {
		t.Helper()
		pg, err := s.List(ctx, me, "")
		if err != nil {
			t.Fatal(err)
		}
		return pg.Items
	}

	react := func(n int) { notify(Event{Kind: Reaction, Recipient: id(1), Actor: id(n), PostID: "p"}) }
	react(1) // yourself: nothing
	react(2)
	react(3)
	react(2) // again: moves to the front, no duplicate
	if it := list(); len(it) != 1 || len(it[0].Actors) != 2 || it[0].Actors[0].ID != id(2) || it[0].HasMore || !it[0].New {
		t.Fatalf("two people, grouped: %+v", it)
	}
	react(4)
	if it := list(); len(it) != 1 || !it[0].HasMore || it[0].Actors[0].ID != id(4) {
		t.Fatalf("a third person is “and others”: %+v", it)
	}
	if has, _ := s.HasUnseen(ctx, id(1)); !has {
		t.Fatal("dot should show")
	}

	// Once seen, a new reaction starts a new row.
	pg, err := s.List(ctx, me, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkSeen(ctx, me, pg.SeenAt); err != nil {
		t.Fatal(err)
	}
	if has, _ := s.HasUnseen(ctx, id(1)); has {
		t.Fatal("dot should clear")
	}
	react(5)
	if it := list(); len(it) != 2 || !it[0].New || it[1].New {
		t.Fatalf("new row above the seen one: %+v", it)
	}

	// Switches off: not created. Always-on kinds still are; Slop never names anyone; folding notifies once.
	if p := page(t, s, me).Prefs; p != (Prefs{true, true, true, true, true}) {
		t.Fatalf("every switch starts on: %+v", p)
	}
	off := false
	if p, err := s.UpdateSettings(ctx, me, PrefsChange{Reactions: &off}); err != nil || p != (Prefs{false, true, true, true, true}) {
		t.Fatalf("only reactions change: %+v %v", p, err)
	}
	if p, err := s.UpdateSettings(ctx, me, PrefsChange{BookClubs: &off}); err != nil || p != (Prefs{false, true, true, false, true}) || page(t, s, me).Prefs != p {
		t.Fatalf("book clubs saved: %+v %v", p, err)
	}
	react(3)
	notify(Event{Kind: Slop, Recipient: id(1), PostID: "p", Reason: "filler text"})
	notify(Event{Kind: Folded, Recipient: id(1), PostID: "p"})
	notify(Event{Kind: Folded, Recipient: id(1), PostID: "p"})
	it := list()
	if len(it) != 4 || it[0].Kind != Folded || it[1].Kind != Slop || it[1].Reason != "filler text" || len(it[1].Actors) != 0 {
		t.Fatalf("reactions off, one slop, one fold: %+v", it)
	}

	if n, err := s.Prune(ctx, -time.Hour); err != nil || n != 4 {
		t.Fatalf("prune all: %d %v", n, err)
	}
}

func page(t *testing.T, s *Service, me *auth.Actor) *Page {
	t.Helper()
	pg, err := s.List(context.Background(), me, "")
	if err != nil {
		t.Fatal(err)
	}
	return pg
}

func TestClubKinds(t *testing.T) {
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
	for n := 1; n <= 5; n++ {
		exec(`INSERT INTO users (id, handle, display_name, color) VALUES ($1, $2, 'U', 'teal')`, id(n), fmt.Sprint("user", n))
	}
	// User 1 hosts on track t; user 2 is a member on track m; chapter 2 is "Two".
	exec(`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t', $1, 't', 'T'), ('m', $2, 'm', 'M')`, id(1), id(2))
	exec(`INSERT INTO clubs (id, slug, host_id, title, question, starts_on, pace_days, cap, cover_path)
	      VALUES ('c', 'book', $1, 'Book', 'Why?', '2027-01-04', 7, 30, 'covers/c.jpg')`, id(1))
	exec(`INSERT INTO club_members (club_id, user_id, track_id) VALUES ('c', $1, 't'), ('c', $2, 'm')`, id(1), id(2))
	exec(`INSERT INTO club_chapters (id, club_id, position, title) VALUES ('ch1', 'c', 1, 'One'), ('ch2', 'c', 2, 'Two')`)
	notify := func(e Event) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Notify(ctx, tx, e) }); err != nil {
			t.Fatalf("%s: %v", e.Kind, err)
		}
	}
	for _, n := range []int{3, 4, 5, 4} { // 4 asks again: still counted once
		notify(Event{Kind: ClubRequest, Recipient: id(1), Actor: id(n), TrackID: "t"})
	}
	notify(Event{Kind: ClubApproved, Recipient: id(2), Actor: id(1), TrackID: "t"})
	notify(Event{Kind: ClubRemoved, Recipient: id(2), Actor: id(1), TrackID: "t"})
	notify(Event{Kind: ChapterOpen, Recipient: id(2), TrackID: "m", Chapter: 2})

	host := &auth.Actor{UserID: id(1)}
	it := page(t, s, host).Items
	if len(it) != 1 || it[0].Kind != ClubRequest || it[0].Count != 2 || it[0].Actors[0].ID != id(4) || it[0].Club.Full ||
		*it[0].Club.CoverPath != "covers/c.jpg" {
		t.Fatalf("three people asked: %+v %+v", it, it[0].Club)
	}
	it = page(t, s, &auth.Actor{UserID: id(2)}).Items
	if len(it) != 3 || it[0].Kind != ChapterOpen || it[0].Chapter != 2 || it[0].ChapterTitle != "Two" || *it[0].Club.CoverPath != "covers/c.jpg" ||
		it[1].Kind != ClubRemoved || it[1].Actors[0].ID != id(1) ||
		it[2].Kind != ClubApproved || len(it[2].Actors) != 1 || it[2].Actors[0].ID != id(1) || it[2].Club.StartsOn != "2027-01-04" {
		t.Fatalf("member notices: %+v", it)
	}

	// Full is worked out when the list is read: fill the read to its cap of 30.
	exec(`INSERT INTO users (id, handle, display_name, color) SELECT gen_random_uuid(), 'filler' || g, 'U', 'teal' FROM generate_series(1, 28) g`)
	exec(`INSERT INTO tracks (id, owner_id, slug, title) SELECT 'f' || handle, id, 'f', 'F' FROM users WHERE handle LIKE 'filler%'`)
	exec(`INSERT INTO club_members (club_id, user_id, track_id) SELECT 'c', id, 'f' || handle FROM users WHERE handle LIKE 'filler%'`)
	if it := page(t, s, host).Items; !it[0].Club.Full {
		t.Fatalf("full now: %+v", it[0].Club)
	}

	// With book clubs off, none of the four kinds is created.
	exec(`UPDATE users SET notify_book_clubs = false WHERE id = $1`, id(5))
	notify(Event{Kind: ClubRequest, Recipient: id(5), Actor: id(3), TrackID: "t"})
	notify(Event{Kind: ClubApproved, Recipient: id(5), Actor: id(1), TrackID: "t"})
	notify(Event{Kind: ClubRemoved, Recipient: id(5), Actor: id(1), TrackID: "t"})
	notify(Event{Kind: ChapterOpen, Recipient: id(5), TrackID: "t", Chapter: 1})
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE recipient_id = $1`, id(5)).Scan(&n); err != nil || n != 0 {
		t.Fatalf("book clubs off: %d notices, %v", n, err)
	}
}
