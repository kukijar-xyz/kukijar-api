package clubs

import (
	"testing"
	"time"
)

func TestOpenToday(t *testing.T) {
	k := newClub(t) // three chapters a week apart, from today
	member := k.person()
	k.join(member)
	day := Today()
	sent := func(chapter int) int {
		return k.int("SELECT count(*) FROM notifications WHERE kind = 'chapter_open' AND (data->>'chapter')::int = $1", chapter)
	}
	run := func(d time.Time, want int) {
		t.Helper()
		if n, err := k.s.openOn(k.ctx, d); err != nil || n != want {
			t.Fatalf("%s: %d members, %v", d.Format(time.DateOnly), n, err)
		}
	}

	run(day, 2) // the host and the member
	run(day, 2) // the second run checks them again ...
	if n := sent(1); n != 2 {
		t.Fatalf("chapter 1: %d notices after two runs", n) // ... and sends nothing new
	}
	if n := k.notices(member, "chapter_open"); n != 1 {
		t.Fatalf("member: %d notices", n)
	}
	run(day.AddDate(0, 0, 1), 0) // no chapter opens between
	run(day.AddDate(0, 0, 7), 2)
	if n := sent(2); n != 2 {
		t.Fatalf("chapter 2: %d notices", n)
	}
	run(day.AddDate(0, 0, 21), 0) // the read is over: no chapter 4

	k.exec("UPDATE clubs SET ended_at = now()") // an early end opened every chapter already
	run(day.AddDate(0, 0, 14), 0)
}
