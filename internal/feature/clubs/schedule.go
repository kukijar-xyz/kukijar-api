package clubs

import "time"

// Today is the date in UTC: a chapter opens on one day for every member, whatever their zone.
func Today() time.Time {
	y, m, d := time.Now().UTC().Date()
