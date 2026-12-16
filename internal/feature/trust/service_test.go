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
func (f *fixture) run(monday time.Time) int {
	f.t.Helper()
	n, err := f.s.runWeek(f.ctx, monday.AddDate(0, 0, 7).Add(time.Hour))
	if err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) trust(id string) float64 {
	f.t.Helper()
	var t float32
	if err := f.pool.QueryRow(f.ctx, `SELECT trust FROM users WHERE id = $1`, id).Scan(&t); err != nil {
		f.t.Fatal(err)
	}
	return round(float64(t))
}

func (f *fixture) events(id, kind string) int {
	var n int
	f.pool.QueryRow(f.ctx, `SELECT count(*) FROM trust_events WHERE user_id = $1 AND kind = $2`, id, kind).Scan(&n)
	return n
}

func (f *fixture) want(id string, trust float64, when string) {
	f.t.Helper()
	if got := f.trust(id); got != trust {
		f.t.Fatalf("%s: trust %v, want %v", when, got, trust)
	}
}

func weeks(n int) time.Time { return w1.AddDate(0, 0, 7*n) }

// The RFC 5 example: three folds, one unfold, then the rest expire.
func TestFoldsAndRefunds(t *testing.T) {
	f := newFixture(t)
	a := f.member(1.2)
	old := w1.AddDate(0, 0, -30) // no weekly gain, and no break before the expiry run
	f.post(a, old, true)
	kb := f.post(a, old, true)
	f.post(a, old, true)

	if n := f.run(w1); n != 1 {
		t.Fatalf("members done: %d", n)
	}
	f.want(a, 0.75, "three folds")
	if n := f.run(w1); n != 0 {
		t.Fatalf("a second run in the same week did %d members", n)
	}
	f.want(a, 0.75, "second run")

	f.setFolded(kb, false)
	f.run(weeks(1))
	f.want(a, 0.9, "B unfolds")

	// Past the 90 days: A and C come back while still folded. Then 60 days without a kuki starts the drift.
	expiry := weeks(15)
	f.run(expiry)
	f.want(a, 1.18, "A and C expire, then the break drift")
	f.run(weeks(16))
	f.want(a, 1.16, "still folded after expiry: not charged again, only the drift")
	if n := f.events(a, "fold"); n != 3 {
		t.Fatalf("fold events: %d", n)
	}

	// B folds again after a run saw it unfolded: a new penalty.
	f.setFolded(kb, true)
	f.run(weeks(17))
	f.want(a, 1.0, "B folds again: 1.01, then the drift stops at 1.0")
}

func TestFoldFloorAndDelete(t *testing.T) {
	f := newFixture(t)
	low := f.member(0.4)
	f.post(low, w1.AddDate(0, 0, -10), true)
	f.run(w1)
	f.want(low, 0.3, "floor")
	var amount float32
	f.pool.QueryRow(f.ctx, `SELECT amount FROM trust_events WHERE user_id = $1 AND kind = 'fold'`, low).Scan(&amount)
	if round(float64(amount)) != -0.1 {
		t.Fatalf("stored loss %v, want the real -0.1", amount)
	}

	d := f.member(1.0)
	gone := f.post(d, w1.AddDate(0, 0, -10), true)
	f.run(w1)
	f.exec(`DELETE FROM posts WHERE id = $1`, gone)
	f.run(weeks(1))
	f.want(d, 0.85, "deleted folded kuki: no early refund")
	f.run(weeks(14))
	f.want(d, 1.0, "refund at expiry")
}

func TestRefundStopsAt2(t *testing.T) {
	f := newFixture(t)
	a := f.member(1.9)
	k := f.post(a, w1.AddDate(0, 0, -10), true)
	f.run(w1)
	f.exec(`UPDATE users SET trust = 1.95 WHERE id = $1`, a) // gains in between
	f.setFolded(k, false)
	f.run(weeks(1))
	f.want(a, 2.0, "refund near the top")
}

// Kukis folded at launch got an open fold of 0 from the migration.
func TestLaunchFoldsCostNothing(t *testing.T) {
	f := newFixture(t)
	a := f.member(1.0)
	k := f.post(a, w1.AddDate(0, 0, -10), true)
	f.exec(`INSERT INTO trust_events (id, user_id, kind, week, post_id, amount, ends_at) VALUES ('launch', $1, 'fold', $2, $3, 0, $4)`,
		a, w1, k, w1.AddDate(0, 0, 90))
	f.run(w1)
	f.want(a, 1.0, "launch fold")
	f.run(weeks(14))
	f.want(a, 1.0, "after the 90 days, still folded")
	f.setFolded(k, false)
	f.run(weeks(15))
	f.want(a, 1.0, "unfold refunds 0")
}

func TestGains(t *testing.T) {
	f := newFixture(t)
	a := f.member(1.0)
	r1, r2, r3 := f.member(1.0), f.member(1.0), f.member(1.0)

	k := f.post(a, w1.Add(time.Hour), false)
	f.post(a, w1.Add(2*time.Hour), false) // more kukis in the same week add nothing
	f.react(r1, k)
	f.react(r2, k)
	f.run(w1)
	f.want(a, 1.02, "weekly gain; 2 members are not enough")

	f.save(r3, k)
	f.run(weeks(1))
	f.want(a, 1.05, "3 members: kuki gain")

	f.save(r1, k) // reacts and saves: still one member, now 2 saves
	f.run(weeks(2))
	f.want(a, 1.07, "saves gain in a later week")
	f.run(weeks(3))
	f.want(a, 1.07, "each gain once")

	b := f.member(1.0)
	kb := f.post(b, w1.Add(time.Hour), false)
	f.react(r1, kb)
	f.save(r2, kb)
	f.save(r3, kb)
	f.run(w1)
	f.want(b, 1.05, "0.07 earned, 0.05 applied")
	f.run(weeks(1))
	f.want(b, 1.05, "the saves gain cut to 0 is not earned again")

	folded := f.member(1.0)
	f.post(folded, w1.Add(time.Hour), true)
	f.post(folded, w1.Add(2*time.Hour), false)
	f.run(w1)
	f.want(folded, 0.85, "a folded kuki this week: fold, no weekly gain")
}

func TestCountingMembers(t *testing.T) {
	f := newFixture(t)
	r1, r2, r3 := f.member(1.0), f.member(1.0), f.member(1.0)
	newbie, low := f.member(1.0), f.member(0.7)
	f.exec(`UPDATE users SET probation = true WHERE id = $1`, newbie)
	author := f.member(1.0)
	f.exec(`UPDATE users SET probation = true WHERE id = $1`, author)

	k := f.post(author, w1.AddDate(0, 0, -3), false)
	for _, u := range []string{r1, r2, newbie, low} {
		f.react(u, k)
	}
	f.run(w1)
	if f.events(author, "kuki") != 0 {
		t.Fatal("counted a member on probation or with low trust")
	}
	f.react(r3, k)
	f.run(weeks(1))
	if f.events(author, "kuki") != 1 {
		t.Fatal("3 established members should count")
	}

	// One member helps with at most 3 kukis of one author in 30 days.
	busy := f.member(1.0)
	var ks []string
	for range 4 {
		p := f.post(busy, w1.AddDate(0, 0, -3), false)
		f.react(r1, p)
		f.react(r2, p)
		f.react(r3, p)
		ks = append(ks, p)
	}
	f.run(w1)
	f.run(weeks(1))
	if n := f.events(busy, "kuki"); n != 3 {
		t.Fatalf("kuki gains with the same 3 members: %d, want 3", n)
	}
}

func TestBreak(t *testing.T) {
	f := newFixture(t)
	quiet := w1.AddDate(0, 0, -60)
	high, near, low := f.member(1.6), f.member(1.01), f.member(0.9)
	for _, u := range []string{high, near, low} {
		f.post(u, quiet, false)
	}
	never := f.member(1.3) // never posted: no drift

	f.run(w1)
	f.want(high, 1.58, "drift")
	f.want(near, 1.0, "drift stops at 1.0")
	f.want(low, 0.9, "below 1.0: no drift")
	f.want(never, 1.3, "never posted")
	f.run(weeks(1))
	f.want(high, 1.56, "drift again")

	f.post(high, weeks(2).Add(time.Hour), false)
	f.run(weeks(2))
	f.want(high, 1.57, "a new kuki stops the drift and earns half the weekly gain")
}

func TestLevelNotice(t *testing.T) {
	f := newFixture(t)
	up, same, down := f.member(1.48), f.member(1.2), f.member(0.85)
	refunded, quiet := f.member(1.6), f.member(1.51)
	f.post(up, w1.Add(time.Hour), false)
	f.post(same, w1.Add(time.Hour), false)
	fold := f.post(down, w1.Add(time.Hour), true)
	unfold := f.post(refunded, w1.AddDate(0, 0, -30), true) // old: no weekly gain, no break
	f.post(quiet, w1.AddDate(0, 0, -60), false)
	f.run(w1)
	f.want(up, 1.5, "weekly gain")
	f.want(same, 1.22, "weekly gain")
	f.want(down, 0.7, "fold")
	f.want(refunded, 1.45, "fold")
	f.want(quiet, 1.49, "drift")
	f.setFolded(unfold, false)
	f.run(weeks(1))
	f.want(refunded, 1.6, "unfold")

	notices := func(id string) []string {
		t.Helper()
		rows, err := f.pool.Query(f.ctx, `SELECT data::text || ' ' || coalesce(post_id, '-') FROM notifications
			WHERE recipient_id = $1 AND kind = 'trust_level' ORDER BY created_at, id`, id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var d string
			rows.Scan(&d)
			out = append(out, d)
		}
		return out
	}
	for _, c := range []struct {
		id   string
		want []string
	}{
		{up, []string{`{"up": true, "level": 3} -`}},
		{same, nil},
		{down, []string{`{"up": false, "why": "fold", "level": 1, "until": "2027-03-14T00:00:00Z"} ` + fold}},
		{refunded, []string{
			`{"up": false, "why": "fold", "level": 2, "until": "2027-03-14T00:00:00Z"} ` + unfold,
			`{"up": true, "why": "unfold", "level": 3} ` + unfold,
		}},
		{quiet, []string{`{"up": false, "why": "break", "level": 2} -`}},
	} {
		if got := notices(c.id); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: notices %v, want %v", c.id, got, c.want)
		}
	}
}
