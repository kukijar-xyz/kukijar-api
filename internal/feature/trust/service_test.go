package trust

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestWeekHelpers(t *testing.T) {
	for _, c := range []struct{ at, want string }{
		{"2026-12-13T23:59:00Z", "2026-11-30"}, // Sunday: the week of Dec 7 isn't over yet
		{"2026-12-14T00:00:00Z", "2026-12-07"}, // Monday 00:00: it just ended
		{"2027-01-01T12:00:00Z", "2026-12-21"}, // across a year end
	} {
		at, _ := time.Parse(time.RFC3339, c.at)
		if got := lastFullWeek(at).Format(time.DateOnly); got != c.want {
			t.Errorf("lastFullWeek(%s) = %s, want %s", c.at, got, c.want)
		}
	}
	if got := weekStart(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)); got.Weekday() != time.Monday || got.Day() != 14 {
		t.Errorf("weekStart of a Monday: %v", got)
	}
}

func TestApplyGains(t *testing.T) {
	week, kuki, saves := candidate{kind: "week", amount: weekGain}, candidate{kind: "kuki", amount: kukiGain}, candidate{kind: "saves", amount: savesGain}
	for _, c := range []struct {
		name      string
		trust     float64
		probation bool
		gains     []candidate
		want      float64
		amounts   []float64
	}{
		{"limit 0.05", 1.0, false, []candidate{week, kuki, saves}, 1.05, []float64{0.02, 0.03, 0}},
		{"half from 1.5", 1.6, false, []candidate{week, kuki}, 1.625, []float64{0.01, 0.015}},
		{"just under 1.5", 1.48, false, []candidate{week, kuki}, 1.53, []float64{0.02, 0.03}},
		{"probation stops at 1.2", 1.19, true, []candidate{week}, 1.2, []float64{0.01}},
		{"never above 2.0", 1.99, false, []candidate{week, kuki}, 2.0, []float64{0.01, 0}},
	} {
		applied, got := applyGains(c.trust, c.probation, append([]candidate(nil), c.gains...))
		if got != c.want || len(applied) != len(c.amounts) {
			t.Errorf("%s: trust %v, want %v (%d events)", c.name, got, c.want, len(applied))
			continue
		}
		for i, a := range applied {
			if a.amount != c.amounts[i] {
				t.Errorf("%s: %s amount %v, want %v", c.name, a.kind, a.amount, c.amounts[i])
			}
		}
	}
}

// w1 is the Monday of the first week the tests run.
var w1 = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)

type fixture struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	s    *Service
	n    int
}

func newFixture(t *testing.T) *fixture {
	pool := dbtest.Pool(t)
	return &fixture{t: t, ctx: context.Background(), pool: pool, s: NewService(pool)}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// member adds an established member (past probation) with the given trust.
func (f *fixture) member(trust float32) string {
	f.n++
	id := fmt.Sprintf("00000000-0000-0000-0000-%012d", f.n)
	f.exec(`INSERT INTO users (id, handle, display_name, color, probation, trust) VALUES ($1, $2, 'U', 'blue', false, $3)`,
		id, fmt.Sprintf("member%d", f.n), trust)
	f.exec(`INSERT INTO tracks (id, owner_id, slug, title) VALUES ($1::text, $1::uuid, 't', 'T')`, id)
	return id
}

func (f *fixture) post(author string, at time.Time, folded bool) string {
	f.n++
	id := fmt.Sprintf("p%d", f.n)
	f.exec(`INSERT INTO posts (id, author_id, track_id, created_at, folded) VALUES ($1, $2::uuid, $2::text, $3, $4)`, id, author, at, folded)
	return id
}

func (f *fixture) react(user, post string) {
	f.exec(`INSERT INTO reactions (user_id, post_id, kind, weight) VALUES ($1, $2, 'insight', 1)`, user, post)
}

func (f *fixture) save(user, post string) {
	f.exec(`INSERT INTO saves (user_id, post_id) VALUES ($1, $2)`, user, post)
}

func (f *fixture) setFolded(post string, folded bool) {
	f.exec(`UPDATE posts SET folded = $2 WHERE id = $1`, post, folded)
}

// run is the first job run after the week starting on monday ends.
