package clubs

import "time"

// Today is the date in UTC: a chapter opens on one day for every member, whatever their zone.
func Today() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// OpensOn is the day chapter n (1-based) opens.
func (c Club) OpensOn(n int) time.Time {
	return c.StartsOn.AddDate(0, 0, (n-1)*int(c.PaceDays))
}

// EndsOn is the day after the read: one pace after the last of its chapters opens.
func (c Club) EndsOn(chapters int) time.Time { return c.OpensOn(chapters + 1) }

// IsOpen says members can post to chapter n: its day has come, or the host ended the read.
func (c Club) IsOpen(n int, today time.Time) bool {
	return c.EndedAt != nil || !today.Before(c.OpensOn(n))
}

// Ended says the read is over, on schedule or early.
func (c Club) Ended(chapters int, today time.Time) bool {
	return c.EndedAt != nil || !today.Before(c.EndsOn(chapters))
}

// RequestsOpen says people can still ask to join: until the last chapter opens, and not after an early end.
func (c Club) RequestsOpen(chapters int, today time.Time) bool {
	return c.EndedAt == nil && today.Before(c.OpensOn(chapters))
}
