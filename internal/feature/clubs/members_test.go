package clubs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/feature/roadmaps"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

// club is a read for the member tests: a Steady host, three chapters a week apart from today, and
// the topic "Logic" on the host's track.
type club struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	s    *Service
	host *auth.Actor
	c    *Club
	n    int
}

func newClub(t *testing.T) *club {
	pool := dbtest.Pool(t)
	k := &club{t: t, ctx: context.Background(), pool: pool, s: NewService(pool, nil)}
	k.host = k.person()
	k.exec("UPDATE users SET probation = false, trust = 1.0 WHERE id = $1", k.host.UserID)
	c, err := k.s.Start(k.ctx, k.host, StartInput{Title: "Book", Question: "Why?", Chapters: []string{"One", "Two", "Three"},
		StartsOn: Today(), PaceDays: 7, Topics: []string{"Logic"}, TrackName: "Reading"})
	if err != nil {
		t.Fatal(err)
	}
	k.c = c
	return k
}

// person signs up someone new, on probation like every newcomer.
func (k *club) person() *auth.Actor {
	k.t.Helper()
	k.n++
	a := &auth.Actor{UserID: fmt.Sprintf("00000000-0000-0000-0000-0000000000%02d", k.n)}
	if _, err := users.NewService(k.pool).Onboard(k.ctx, a, users.OnboardInput{Handle: fmt.Sprint("user", k.n), DisplayName: "U"}); err != nil {
		k.t.Fatal(err)
	}
	return a
}

func (k *club) exec(sql string, args ...any) {
	k.t.Helper()
	if _, err := k.pool.Exec(k.ctx, sql, args...); err != nil {
		k.t.Fatal(err)
	}
}

func (k *club) int(sql string, args ...any) int {
	k.t.Helper()
	var n int
	if err := k.pool.QueryRow(k.ctx, sql, args...).Scan(&n); err != nil {
		k.t.Fatal(err)
	}
	return n
}

func (k *club) join(a *auth.Actor) {
	k.t.Helper()
	if err := k.s.Request(k.ctx, a, k.c.Slug, "I like it", "My read"); err != nil {
		k.t.Fatal(err)
	}
	if err := k.s.Approve(k.ctx, k.host, k.c.Slug, a.UserID); err != nil {
		k.t.Fatal(err)
	}
}

func (k *club) track(a *auth.Actor) string {
	k.t.Helper()
	var id string
	if err := k.pool.QueryRow(k.ctx, "SELECT track_id FROM club_members WHERE club_id = $1 AND user_id = $2", k.c.ID, a.UserID).Scan(&id); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *club) step(track string, pos int) string {
	k.t.Helper()
	var id string
	if err := k.pool.QueryRow(k.ctx, "SELECT id FROM roadmap_steps WHERE track_id = $1 AND position = $2", track, pos).Scan(&id); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *club) mayPost(track, step string) error {
	var err error
	if txErr := pgx.BeginFunc(k.ctx, k.pool, func(tx pgx.Tx) error { err = MayPost(k.ctx, tx, track, step); return nil }); txErr != nil {
		k.t.Fatal(txErr)
	}
	return err
}

func (k *club) notices(a *auth.Actor, kind string) int {
	return k.int("SELECT count(*) FROM notifications WHERE recipient_id = $1 AND kind = $2", a.UserID, kind)
}

func TestRequest(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	reader := k.person()

	if err := k.s.Request(ctx, nil, slug, "a", "b"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}
	fields := apperr.Fields(k.s.Request(ctx, reader, slug, " ", strings.Repeat("x", 81)))
	if fields["answer"] == "" || fields["track_name"] == "" {
		t.Fatalf("fields: %v", fields)
	}
	if err := k.s.Request(ctx, reader, "nope", "a", "b"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("no read: %v", err)
	}
	if err := k.s.Request(ctx, k.host, slug, "a", "b"); !errors.Is(err, ErrMember) {
		t.Fatalf("host asks: %v", err)
	}

	// A request tells the host; a second one waits for the first.
	if err := k.s.Request(ctx, reader, slug, "I like it", "My read"); err != nil {
		t.Fatal(err)
	}
	if n := k.notices(k.host, "club_request"); n != 1 {
		t.Fatalf("host notices: %d", n)
	}
	if err := k.s.Request(ctx, reader, slug, "a", "b"); !errors.Is(err, ErrPending) {
		t.Fatalf("pending: %v", err)
	}

	// After a decline, ask again after 7 days; after the second decline, never.
	if err := k.s.Decline(ctx, k.host, slug, reader.UserID); err != nil {
		t.Fatal(err)
	}
	if err := k.s.Request(ctx, reader, slug, "a", "b"); !errors.Is(err, apperr.ErrForbidden) || !strings.Contains(err.Error(), "ask again on") {
		t.Fatalf("too soon: %v", err)
	}
	// The page says so before the reader writes an answer.
	if p, err := k.s.Get(ctx, reader, slug); err != nil || p.State != StateDeclined || p.AskAgain.Before(time.Now().Add(6*24*time.Hour)) {
		t.Fatalf("declined page: %v %v", p, err)
	}
	k.exec("UPDATE club_requests SET updated_at = now() - interval '8 days'")
	if p, err := k.s.Get(ctx, reader, slug); err != nil || p.State != StateNone {
		t.Fatalf("page after 7 days: %v %v", p, err)
	}
	if err := k.s.Request(ctx, reader, slug, "Again", "My read"); err != nil {
		t.Fatalf("after 7 days: %v", err)
	}
	if err := k.s.Decline(ctx, k.host, slug, reader.UserID); err != nil {
		t.Fatal(err)
	}
	k.exec("UPDATE club_requests SET updated_at = now() - interval '8 days'")
	if err := k.s.Request(ctx, reader, slug, "a", "b"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("two declines: %v", err)
	}
	if p, err := k.s.Get(ctx, reader, slug); err != nil || p.State != StateDeclined || !p.AskAgain.IsZero() {
		t.Fatalf("blocked page: %v %v", p, err)
	}

	// Requests close when the host falls below Steady, and when the last chapter opens.
	other := k.person()
	k.exec("UPDATE users SET trust = 0.5 WHERE id = $1", k.host.UserID)
	if err := k.s.Request(ctx, other, slug, "a", "b"); !errors.Is(err, ErrClosed) {
		t.Fatalf("low host trust: %v", err)
	}
	k.exec("UPDATE users SET trust = 1.0 WHERE id = $1", k.host.UserID)
	k.exec("UPDATE clubs SET starts_on = starts_on - 14")
	if err := k.s.Request(ctx, other, slug, "a", "b"); !errors.Is(err, ErrClosed) {
		t.Fatalf("last chapter open: %v", err)
	}
}

func TestApprove(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	onProbation, full, other := k.person(), k.person(), k.person()
	k.exec("UPDATE users SET probation = false WHERE id = $1", full.UserID)
	for _, a := range []*auth.Actor{onProbation, full, other} {
		if err := k.s.Request(ctx, a, slug, "I like it", "My read"); err != nil {
			t.Fatal(err)
		}
	}

	// Only the host decides.
	if err := k.s.Approve(ctx, other, slug, onProbation.UserID); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("not the host: %v", err)
	}
	if err := k.s.Decline(ctx, other, slug, onProbation.UserID); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("not the host declines: %v", err)
	}
	if err := k.s.Approve(ctx, k.host, slug, k.person().UserID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("no request: %v", err)
	}

	// A member on probation joins like everyone: a track with the chapters and the host track's topics.
	if err := k.s.Approve(ctx, k.host, slug, onProbation.UserID); err != nil {
		t.Fatal(err)
	}
	track := k.track(onProbation)
	if n := k.int("SELECT count(*) FROM roadmap_steps WHERE track_id = $1 AND chapter_id IS NOT NULL", track); n != 3 {
		t.Fatalf("steps: %d", n)
	}
	if n := k.int("SELECT count(*) FROM track_topics tt JOIN topics t ON t.id = tt.topic_id WHERE tt.track_id = $1 AND t.name = 'Logic'", track); n != 1 {
		t.Fatalf("topics: %d", n)
	}
	if n := k.int("SELECT count(*) FROM club_requests WHERE user_id = $1", onProbation.UserID); n != 0 {
		t.Fatalf("request stays: %d", n)
	}
	if n := k.notices(onProbation, "club_approved"); n != 1 {
		t.Fatalf("approved notices: %d", n)
	}

	// A late member can post to every chapter that is open.
	k.exec("UPDATE clubs SET starts_on = starts_on - 7")
	if err := k.s.Approve(ctx, k.host, slug, full.UserID); err != nil {
		t.Fatal(err)
	}
	late := k.track(full)
	for pos, open := range map[int]bool{1: true, 2: true, 3: false} {
		if err := k.mayPost(late, k.step(late, pos)); (err == nil) != open {
			t.Errorf("chapter %d: %v", pos, err)
		}
	}

	// A decline clears the answer.
	if err := k.s.Decline(ctx, k.host, slug, other.UserID); err != nil {
		t.Fatal(err)
	}
	if n := k.int("SELECT count(*) FROM club_requests WHERE user_id = $1 AND answer IS NULL AND status = 'declined' AND declines = 1", other.UserID); n != 1 {
		t.Fatal("declined request keeps its answer")
	}

	// A full read takes nobody; the request waits.
	k.exec("ALTER TABLE clubs DROP CONSTRAINT clubs_cap_check")
	k.exec("UPDATE clubs SET cap = 3")
	k.exec("UPDATE club_requests SET status = 'pending'")
	if err := k.s.Approve(ctx, k.host, slug, other.UserID); !errors.Is(err, ErrFull) {
		t.Fatalf("full: %v", err)
	}
	if n := k.int("SELECT count(*) FROM club_requests WHERE user_id = $1", other.UserID); n != 1 {
		t.Fatal("a refused approval lost the request")
	}
}

func TestLeaveAndRemove(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	leaver, removed := k.person(), k.person()
	k.join(leaver)
	k.join(removed)

	if err := k.s.Leave(ctx, k.host, slug); !errors.Is(err, ErrHostStay) {
		t.Fatalf("host leaves: %v", err)
	}
	if err := k.s.Remove(ctx, k.host, slug, k.host.UserID); !errors.Is(err, ErrHostStay) {
		t.Fatalf("host removes self: %v", err)
	}

	// After leaving, the track is a normal track with its kuki, and its owner can edit the roadmap.
	track := k.track(leaver)
	step := k.step(track, 1)
	k.exec("INSERT INTO posts (id, author_id, track_id, step_id) VALUES ('p1', $1, $2, $3)", leaver.UserID, track, step)
	if err := k.s.Leave(ctx, leaver, slug); err != nil {
		t.Fatal(err)
	}
	if n := k.int("SELECT count(*) FROM roadmap_steps WHERE track_id = $1 AND chapter_id IS NOT NULL", track); n != 0 {
		t.Fatalf("steps keep chapters: %d", n)
	}
	if n := k.int("SELECT count(*) FROM posts WHERE id = 'p1' AND track_id = $1 AND step_id = $2", track, step); n != 1 {
		t.Fatal("the kuki moved")
	}
	version := k.int("SELECT version FROM roadmaps WHERE track_id = $1", track)
	if _, err := roadmaps.NewService(k.pool, markdown.NewStep()).Save(ctx, leaver, track, version, []roadmaps.StepInput{{ID: step, Title: "Mine now"}}); err != nil {
		t.Fatalf("edit after leaving: %v", err)
	}
	if err := k.s.Leave(ctx, leaver, slug); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("leave twice: %v", err)
	}

	// Only the host removes, and the member hears of it.
	if err := k.s.Remove(ctx, leaver, slug, removed.UserID); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("not the host: %v", err)
	}
	if err := k.s.Remove(ctx, k.host, slug, removed.UserID); err != nil {
		t.Fatal(err)
	}
	if n := k.notices(removed, "club_removed"); n != 1 {
		t.Fatalf("removed notices: %d", n)
	}
	if n := k.int("SELECT count(*) FROM club_members WHERE club_id = $1", k.c.ID); n != 1 {
		t.Fatalf("members: %d", n)
	}
}

func TestEnd(t *testing.T) {
	k := newClub(t)
	ctx, slug := k.ctx, k.c.Slug
	k.exec("UPDATE clubs SET starts_on = starts_on + 7") // nothing open yet
	member := k.person()
	k.join(member)

	if err := k.s.End(ctx, member, slug); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("not the host: %v", err)
	}
	if err := k.s.End(ctx, k.host, slug); err != nil {
		t.Fatal(err)
	}
	track := k.track(member)
	for pos := 1; pos <= 3; pos++ {
		if err := k.mayPost(track, k.step(track, pos)); err != nil {
			t.Errorf("chapter %d after the end: %v", pos, err)
		}
	}
	if err := k.s.Request(ctx, k.person(), slug, "a", "b"); !errors.Is(err, ErrClosed) {
		t.Fatalf("request after the end: %v", err)
	}
	if n := k.int("SELECT count(*) FROM club_members WHERE club_id = $1", k.c.ID); n != 2 {
		t.Fatalf("members after the end: %d", n)
	}
}
