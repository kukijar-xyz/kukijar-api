package roadmaps

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func TestRoadmap(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, markdown.NewStep())
	owner := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	other := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000002"}
	for i, a := range []*auth.Actor{owner, other} {
		if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: []string{"owner", "other"}[i], DisplayName: "U"}); err != nil {
			t.Fatal(err)
		}
	}
	// The owner stays on probation: roadmaps are open to every track owner.
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 'one', 'One'), ('t2', $1, 'two', 'Two')`, owner.UserID)
	post := func(id, stepID string) {
		mustExec(`WITH p AS (INSERT INTO posts (id, author_id, track_id, step_id) VALUES ($1, $2, 't1', $3) RETURNING id)
			INSERT INTO chunks SELECT id, 1, 'x', '<p>x</p>' FROM p`, id, owner.UserID, stepID)
	}

	if _, err := s.Get(ctx, "t1"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("no roadmap yet: %v", err)
	}
	if ok, err := s.Exists(ctx, "t1"); ok || err != nil {
		t.Fatalf("exists before create: %v %v", ok, err)
	}
	if st, err := s.Steps(ctx, "t1"); err != nil || len(st) != 0 {
		t.Fatalf("steps without roadmap: %v %v", st, err)
	}

	// Create; empty rows are dropped.
	v, err := s.Save(ctx, owner, "t1", 0, []StepInput{{Title: " Read  the paper ", BodyMD: "**now**"}, {}, {Title: "Build"}, {Title: "Ship"}})
	if err != nil || v != 2 {
		t.Fatalf("create: %d %v", v, err)
	}
	rm, err := s.Get(ctx, "t1")
	if err != nil || len(rm.Steps) != 3 || rm.Steps[0].Title != "Read the paper" || rm.Steps[0].BodyHTML != "<p><strong>now</strong></p>\n" || rm.Version != v {
		t.Fatalf("get: %+v %v", rm, err)
	}
	if ok, err := s.Exists(ctx, "t1"); !ok || err != nil {
		t.Fatalf("exists after create: %v %v", ok, err)
	}
	a, b, c := rm.Steps[0], rm.Steps[1], rm.Steps[2]
	if err := s.SetChecked(ctx, owner, "t1", b.ID, true); err != nil {
		t.Fatal(err)
	}
	post("k1", b.ID)

	// Reorder and rename: IDs, checks and kuki links stay with their steps. The version is what Save returned.
	if _, err := s.Save(ctx, owner, "t1", 0, []StepInput{{Title: "x"}}); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("create over an existing roadmap: %v", err)
	}
	v, err = s.Save(ctx, owner, "t1", v, []StepInput{{ID: c.ID, Title: "Ship it"}, {ID: b.ID, Title: b.Title}, {ID: a.ID, Title: a.Title}, {ID: "made-up", Title: "New"}})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.Steps(ctx, "t1")
	if len(st) != 4 || st[0].ID != c.ID || st[0].Title != "Ship it" || st[1].ID != b.ID || st[1].CheckedAt == nil || st[1].Kukis != 1 || st[1].Position != 2 || st[3].ID == "made-up" {
		t.Fatalf("after reorder: %+v", st)
	}
	byStep, err := posts.NewService(pool, us, markdown.New("")).ByStep(ctx, "t1")
	if err != nil || len(byStep) != 1 || len(byStep[b.ID]) != 1 || byStep[b.ID][0].Post.ID != "k1" {
		t.Fatalf("kukis on step: %+v %v", byStep, err)
	}

	// A stale version conflicts.
	if _, err := s.Save(ctx, owner, "t1", v-1, []StepInput{{Title: "late"}}); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("stale save: %v", err)
	}

	// Limits: each fails with a field error, all at once.
	var ve *apperr.ValidationError
	many := make([]StepInput, MaxSteps+1)
	for i := range many {
		many[i].Title = "s"
	}
	for name, in := range map[string][]StepInput{
		"steps":          many,
		"steps[0].title": {{Title: strings.Repeat("é", MaxTitle+1)}},
		"steps[1].body":  {{Title: "ok"}, {Title: "long", BodyMD: strings.Repeat("a", MaxBody+1)}},
		"steps[2].title": {{Title: "ok"}, {}, {BodyMD: "text, no title"}},
	} {
		_, err := s.Save(ctx, owner, "t1", v, in)
		if !errors.As(err, &ve) || !strings.Contains(err.Error(), name+":") {
			t.Errorf("%s: want field error, got %v", name, err)
		}
	}
	if v, err = s.Save(ctx, owner, "t1", v, []StepInput{{Title: "ok", BodyMD: "[a](https://example.com/" + strings.Repeat("x", 3000) + ") " + strings.Repeat("b", MaxBody-2)}}); err != nil {
		t.Errorf("link address counted: %v", err)
	}

	// Another track's step can't be pulled in.
	if _, err := s.Save(ctx, owner, "t2", 0, []StepInput{{Title: "own"}}); err != nil {
		t.Fatal(err)
	}
	other2, _ := s.Steps(ctx, "t2")
	if _, err := s.Save(ctx, owner, "t1", v, []StepInput{{ID: other2[0].ID, Title: "stolen"}}); !errors.As(err, &ve) {
		t.Fatalf("foreign step: %v", err)
	}

	// Only the owner writes.
	if _, err := s.Save(ctx, other, "t1", v, []StepInput{{Title: "mine"}}); !errors.Is(err, ErrNotOwner) || !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("stranger saved: %v", err)
	}
	if err := s.SetChecked(ctx, other, "t1", st[0].ID, true); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("stranger checked: %v", err)
	}
	if err := s.Delete(ctx, other, "t1"); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("stranger deleted: %v", err)
	}
	if err := s.SetChecked(ctx, owner, "t1", other2[0].ID, true); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("checked another track's step: %v", err)
	}

	// Deleting a step, then the roadmap, keeps the kukis.
	if v, err = s.Save(ctx, owner, "t1", v, []StepInput{{Title: "gone"}, {Title: "stays"}}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Steps(ctx, "t1")
	post("k2", st[0].ID)
	if _, err := s.Save(ctx, owner, "t1", v, []StepInput{{ID: st[1].ID, Title: st[1].Title}}); err != nil {
		t.Fatal(err)
	}
	var stepID *string
	if err := pool.QueryRow(ctx, `SELECT step_id FROM posts WHERE id = 'k2'`).Scan(&stepID); err != nil || stepID != nil {
		t.Fatalf("kuki of deleted step: %v %v", stepID, err)
	}
	if err := s.Delete(ctx, owner, "t1"); err != nil {
		t.Fatal(err)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE track_id = 't1' AND step_id IS NULL`).Scan(&n)
	if n != 2 {
		t.Fatalf("kukis after roadmap delete: %d", n)
	}
	if err := s.Delete(ctx, owner, "t1"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}

	// Deleting a track deletes its roadmap.
	mustExec(`DELETE FROM tracks WHERE id = 't2'`)
	pool.QueryRow(ctx, `SELECT count(*) FROM roadmap_steps`).Scan(&n)
	if _, err := s.Get(ctx, "t2"); !errors.Is(err, apperr.ErrNotFound) || n != 0 {
		t.Fatalf("roadmap after track delete: %v, %d steps", err, n)
	}
}

func TestCurrentAndFaint(t *testing.T) {
	now := time.Now()
	steps := []Step{{ID: "a", CheckedAt: &now, Kukis: 1}, {ID: "b", CheckedAt: &now}, {ID: "c"}, {ID: "d", CheckedAt: &now}}
	if c := Current(steps); c == nil || c.ID != "c" {
		t.Fatalf("current: %+v", c)
	}
	if Faint(steps[0]) || !Faint(steps[1]) || Faint(steps[2]) {
		t.Fatal("faint")
	}
	if Current(steps[:2]) != nil || Current(nil) != nil {
		t.Fatal("all checked has no current step")
	}
}

func TestDefaultStep(t *testing.T) {
	now := time.Now()
	steps := []Step{{ID: "a", CheckedAt: &now}, {ID: "b"}, {ID: "c"}}
	done := []Step{{ID: "a", CheckedAt: &now}}
	str := func(s string) *string { return &s }
	cases := []struct {
		name  string
		steps []Step
		want  *string
		got   string
	}{
		{"new kuki: the current step", steps, nil, "b"},
		{"from the step link", steps, str("c"), "c"},
		{"a checked step can be picked", steps, str("a"), "a"},
		{"draft with no step keeps none", steps, str(""), ""},
		{"draft step deleted: the current step", steps, str("gone"), "b"},
		{"all checked: no step", done, nil, ""},
		{"no roadmap", nil, nil, ""},
	}
	for _, c := range cases {
		if got := DefaultStep(c.steps, c.want); got != c.got {
			t.Errorf("%s: %q, want %q", c.name, got, c.got)
		}
	}
}

// A book club owns the roadmap of a member's track: its owner can't change it. Other tracks still can.
func TestClubRoadmapLocked(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	s := NewService(pool, markdown.NewStep())
	owner := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	for _, sql := range []string{
		`INSERT INTO users (id, handle, display_name, color) VALUES ($1, 'owner', 'O', 'teal')`,
		`INSERT INTO tracks (id, owner_id, slug, title) VALUES ('club', $1, 'club', 'Club'), ('own', $1, 'own', 'Own')`,
		`INSERT INTO clubs (id, slug, host_id, title, question, starts_on, pace_days, cap) VALUES ('c', 'c', $1, 'Book', 'Why?', now(), 7, 30)`,
		`INSERT INTO club_chapters (id, club_id, position, title) VALUES ('ch1', 'c', 1, 'One')`,
		`INSERT INTO roadmaps (track_id) VALUES ('club')`,
		`INSERT INTO roadmap_steps (id, track_id, position, title, chapter_id) VALUES ('s1', 'club', 1, 'One', 'ch1')`,
	} {
		if _, err := pool.Exec(ctx, strings.ReplaceAll(sql, "$1", "'"+owner.UserID+"'")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Save(ctx, owner, "club", 1, []StepInput{{ID: "s1", Title: "Renamed"}}); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("save: %v", err)
	}
	if err := s.SetChecked(ctx, owner, "club", "s1", true); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("check: %v", err)
	}
	if err := s.Delete(ctx, owner, "club"); !errors.Is(err, apperr.ErrForbidden) {
		t.Errorf("delete: %v", err)
	}
	if _, err := s.Save(ctx, owner, "own", 0, []StepInput{{Title: "Mine"}}); err != nil {
		t.Errorf("own track: %v", err)
	}
}
