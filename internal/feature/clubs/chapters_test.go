package clubs

import (
	"errors"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

func TestEditChapters(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	member := k.person()
	k.join(member)
	ch := func() []ClubChapter {
		list, err := New(k.pool).Chapters(ctx, k.c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	old := ch() // chapter One is open today; Two and Three are not
	one, two, three := old[0].ID, old[1].ID, old[2].ID
	track := k.track(member)
	k.exec("INSERT INTO posts (id, author_id, track_id, step_id) VALUES ('p1', $1, $2, $3)", member.UserID, track, k.step(track, 1))

	if err := k.s.EditChapters(ctx, member, slug, []ChapterEdit{{ID: one, Title: "x"}}); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("not the host: %v", err)
	}
	for name, edits := range map[string][]ChapterEdit{
		"move an open chapter":   {{ID: two, Title: "Two"}, {ID: one, Title: "One"}, {ID: three, Title: "Three"}},
		"delete an open chapter": {{ID: two, Title: "Two"}, {ID: three, Title: "Three"}},
		"41 chapters":            append([]ChapterEdit{{ID: one, Title: "One"}}, make40()...),
	} {
		if err := k.s.EditChapters(ctx, k.host, slug, edits); apperr.Fields(err)["chapters"] == "" {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Rename the open chapter, swap the others and add one at the end: every member's roadmap follows.
	version := k.int("SELECT version FROM roadmaps WHERE track_id = $1", track)
	if err := k.s.EditChapters(ctx, k.host, slug, []ChapterEdit{
		{ID: one, Title: "Prologue"}, {ID: three, Title: "Three"}, {ID: two, Title: "Two"}, {Title: "Four"},
	}); err != nil {
		t.Fatal(err)
	}
	want := "Prologue,Three,Two,Four"
	for _, tr := range []string{track, k.track(k.host)} {
		var got string
		if err := k.pool.QueryRow(ctx, `SELECT string_agg(s.title, ',' ORDER BY s.position) FROM roadmap_steps s
			JOIN club_chapters c ON c.id = s.chapter_id AND c.position = s.position WHERE s.track_id = $1`, tr).Scan(&got); err != nil || got != want {
			t.Fatalf("track %s: %q %v", tr, got, err)
		}
	}
	if v := k.int("SELECT version FROM roadmaps WHERE track_id = $1", track); v != version+1 {
		t.Fatalf("version %d, want %d", v, version+1)
	}
	if n := k.int("SELECT count(*) FROM posts WHERE id = 'p1' AND step_id IS NOT NULL"); n != 1 {
		t.Fatal("the kuki lost its chapter")
	}

	// Delete a chapter that is not open: its steps go from every track.
	if err := k.s.EditChapters(ctx, k.host, slug, []ChapterEdit{{ID: one, Title: "Prologue"}, {ID: three, Title: "Three"}}); err != nil {
		t.Fatal(err)
	}
	if n := k.int("SELECT count(*) FROM roadmap_steps WHERE track_id = $1", track); n != 2 {
		t.Fatalf("steps after delete: %d", n)
	}
}

func make40() []ChapterEdit {
	out := make([]ChapterEdit, MaxChapters)
	for i := range out {
		out[i].Title = "c"
	}
	return out
}
