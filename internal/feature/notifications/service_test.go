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
	if err := s.UpdateSettings(ctx, me, Prefs{Follows: true}); err != nil {
		t.Fatal(err)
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

func TestClubKinds(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-0000000000%02d", n) }
	for n := 1; n <= 3; n++ {
		if _, err := pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color) VALUES ($1, $2, 'U', 'teal')`, id(n), fmt.Sprint("user", n)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t', $1, 't', 'T')`, id(1)); err != nil {
		t.Fatal(err)
	}
	for _, e := range []Event{
		{Kind: ClubRequest, Recipient: id(1), Actor: id(2), TrackID: "t"},
		{Kind: ClubRequest, Recipient: id(1), Actor: id(3), TrackID: "t"}, // joins the first
		{Kind: ClubApproved, Recipient: id(2), Actor: id(1), TrackID: "t"},
		{Kind: ClubRemoved, Recipient: id(2), Actor: id(1), TrackID: "t"},
		{Kind: ChapterOpen, Recipient: id(2), TrackID: "t"},
	} {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Notify(ctx, tx, e) }); err != nil {
			t.Fatalf("%s: %v", e.Kind, err)
		}
	}
	var requests, all int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'club_request'), count(*) FROM notifications`).Scan(&requests, &all); err != nil || requests != 1 || all != 4 {
		t.Fatalf("club requests %d, all %d: %v", requests, all, err)
	}
}
