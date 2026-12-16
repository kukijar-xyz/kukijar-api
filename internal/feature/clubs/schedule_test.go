package clubs

import (
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	ended := day("2027-01-20")
	for _, tc := range []struct {
		name     string
		pace     int
		endedAt  *time.Time
		today    string
		open     []bool // chapters 1 to 3
		ended    bool
		lastOpen string // OpensOn(3)
		endsOn   string // EndsOn(3)
	}{
		{"before start", 7, nil, "2027-01-10", []bool{false, false, false}, false, "2027-01-25", "2027-02-01"},
		{"start day", 7, nil, "2027-01-11", []bool{true, false, false}, false, "2027-01-25", "2027-02-01"},
		{"day before chapter 2", 14, nil, "2027-01-24", []bool{true, false, false}, false, "2027-02-08", "2027-02-22"},
		{"chapter 2 day", 14, nil, "2027-01-25", []bool{true, true, false}, false, "2027-02-08", "2027-02-22"},
		{"last chapter day", 7, nil, "2027-01-25", []bool{true, true, true}, false, "2027-01-25", "2027-02-01"},
		{"day before end", 7, nil, "2027-01-31", []bool{true, true, true}, false, "2027-01-25", "2027-02-01"},
		{"end day", 7, nil, "2027-02-01", []bool{true, true, true}, true, "2027-01-25", "2027-02-01"},
		{"ended early", 14, &ended, "2027-01-20", []bool{true, true, true}, true, "2027-02-08", "2027-02-22"},
	} {
		c := Club{StartsOn: day("2027-01-11"), PaceDays: int32(tc.pace), EndedAt: tc.endedAt}
		today := day(tc.today)
		for i, want := range tc.open {
			if got := c.IsOpen(i+1, today); got != want {
				t.Errorf("%s: chapter %d open = %v", tc.name, i+1, got)
			}
		}
		if got := c.Ended(3, today); got != tc.ended {
			t.Errorf("%s: ended = %v", tc.name, got)
		}
		if got := c.OpensOn(3); !got.Equal(day(tc.lastOpen)) {
			t.Errorf("%s: chapter 3 opens %v", tc.name, got)
		}
		if got := c.EndsOn(3); !got.Equal(day(tc.endsOn)) {
			t.Errorf("%s: ends %v", tc.name, got)
		}
	}
}
