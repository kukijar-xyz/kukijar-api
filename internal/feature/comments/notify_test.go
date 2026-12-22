package comments

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
)

func TestRecipients(t *testing.T) {
	const kuki, thread, writer, m = "K", "T", "W", "M"
	for name, c := range map[string]struct {
		threadAuthor string
		reply        bool
		mentioned    []string
		want         map[string]string
	}{
		"comment":                {"", false, nil, map[string]string{kuki: "comment"}},
		"reply":                  {thread, true, nil, map[string]string{thread: "reply"}},
		"reply to a placeholder": {"", true, nil, map[string]string{}},
		"mention wins":           {thread, true, []string{thread, kuki, m}, map[string]string{thread: "mention", kuki: "mention", m: "mention"}},
		"own kuki":               {"", false, nil, map[string]string{}},
		"own thread":             {writer, true, []string{writer}, map[string]string{}},
	} {
		ka := kuki
		if name == "own kuki" {
			ka = writer
		}
		if got := recipients(ka, c.threadAuthor, c.reply, c.mentioned, writer); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

type note struct {
	To, Kind  string
	Actors    []string
	CommentID string
}

// notes are every notification, by recipient and kind.
func (f fixture) notes(t *testing.T) map[string]note {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT u.handle, n.kind, n.actor_ids::text[], COALESCE(n.comment_id, '')
		FROM notifications n JOIN users u ON u.id = n.recipient_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]note{}
	for rows.Next() {
		var n note
		if err := rows.Scan(&n.To, &n.Kind, &n.Actors, &n.CommentID); err != nil {
			t.Fatal(err)
		}
		if _, dup := out[n.To+" "+n.Kind]; dup {
			t.Fatalf("two %s rows for %s", n.Kind, n.To)
		}
		out[n.To+" "+n.Kind] = n
	}
	return out
}

func TestNotifyGroupAndRetract(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	f.write(t, f.kukiAuthor, nil, "my own kuki") // no self notification
	if n := f.notes(t); len(n) != 0 {
		t.Fatalf("self notification: %v", n)
	}
	c1 := f.write(t, f.a, nil, "first")
	c2 := f.write(t, f.b, nil, "second & more")
	got := f.notes(t)["writer comment"]
	if !slices.Equal(got.Actors, []string{f.b.UserID, f.a.UserID}) || got.CommentID != c2.ID {
		t.Fatalf("grouped: %+v", got)
	}
	page, err := notifications.NewService(f.pool).List(ctx, f.kukiAuthor, "")
	if err != nil || page.Items[0].CommentID != c2.ID || page.Items[0].Excerpt != "second & more" {
		t.Fatalf("list: %+v %v", page.Items, err)
	}

	r1 := f.write(t, f.b, &c1.ID, "a reply")
	f.write(t, f.a, &c1.ID, "my own thread") // no self notification, and the kuki's author isn't told of replies
	n := f.notes(t)
	if got := n["ana reply"]; !slices.Equal(got.Actors, []string{f.b.UserID}) || got.CommentID != r1.ID || len(n) != 2 {
		t.Fatalf("reply: %+v", n)
	}
	if _, err := f.s.Edit(ctx, f.b, r1.ID, text("edited @writer")); err != nil {
		t.Fatal(err)
	}
	if n := f.notes(t); len(n) != 2 {
		t.Fatalf("an edit notified: %v", n)
	}

	// b deletes: the grouped row keeps a and shows a's comment; the reply row has nobody left.
	for _, id := range []string{c2.ID, r1.ID} {
		if err := f.s.Delete(ctx, f.b, id); err != nil {
			t.Fatal(err)
		}
	}
	n = f.notes(t)
	if got := n["writer comment"]; !slices.Equal(got.Actors, []string{f.a.UserID}) || got.CommentID != c1.ID || len(n) != 1 {
		t.Fatalf("after b deleted: %+v", n)
	}
	// The kuki's author removing a's comment (a placeholder stays) takes the last notice too.
	if err := f.s.Delete(ctx, f.kukiAuthor, c1.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.notes(t); len(n) != 0 {
		t.Fatalf("after remove: %v", n)
	}
}

func TestNotifyMentions(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	var on bool
	f.pool.QueryRow(ctx, "SELECT bool_and(notify_comments) FROM users").Scan(&on)
	if !on {
		t.Fatal("the Comments switch starts off")
	}
	c := f.write(t, f.a, nil, "@Writer look: `@bo_b` and $@bo_b$, @nobody, x@bo_b.com")
	n := f.notes(t)
	if got, ok := n["writer mention"]; !ok || got.CommentID != c.ID || len(n) != 1 {
		t.Fatalf("mention only, once: %v", n)
	}
	if _, err := f.s.Edit(ctx, f.a, c.ID, text("now @bo_b too")); err != nil {
		t.Fatal(err)
	}
	if n := f.notes(t); len(n) != 1 {
		t.Fatalf("an edit notified: %v", n)
	}
	f.pool.Exec(ctx, "UPDATE users SET notify_comments = false WHERE handle = 'bo_b'")
	f.write(t, f.a, nil, "@bo_b hello")
	if _, ok := f.notes(t)["bo_b mention"]; ok {
		t.Fatal("notified with the switch off")
	}
	if err := f.s.Delete(ctx, f.a, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.notes(t)["writer mention"]; ok {
		t.Fatal("a deleted comment's mention stayed")
	}
}
