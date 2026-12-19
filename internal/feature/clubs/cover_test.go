package clubs

import (
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

func TestStartCover(t *testing.T) {
	k := newClub(t)
	start := func(isbn string, coverPath string) (*Club, error) {
		host := k.person()
		coverPath = strings.ReplaceAll(coverPath, "{me}", host.UserID)
		k.exec("UPDATE users SET probation = false, trust = 1.0 WHERE id = $1", host.UserID)
		return k.s.Start(k.ctx, host, StartInput{Title: "Book", ISBN: isbn, CoverPath: coverPath, Question: "Why?", Chapters: []string{"One"},
			StartsOn: Today(), PaceDays: 7, TrackName: "Reading"})
	}

	// A cover kukijar-web stored is saved.
	c, err := start("978-1-0981-1906-5", "covers/{me}/mine.jpg")
	if err != nil || *c.Isbn != "9781098119065" || *c.CoverPath != "covers/"+*c.HostID+"/mine.jpg" {
		t.Fatalf("stored cover: %+v %v", c, err)
	}
	// No cover is fine, also with an ISBN: the page draws one.
	if c, err = start("9781098119065", ""); err != nil || c.CoverPath != nil {
		t.Fatalf("no cover: %+v %v", c, err)
	}
	if c, err = start("", ""); err != nil || c.CoverPath != nil || c.Isbn != nil {
		t.Fatalf("no ISBN: %+v %v", c, err)
	}
	// A cover outside the host's folder stops the start; a bad ISBN is a field error.
	for _, path := range []string{"covers/00000000-0000-0000-0000-000000000999/x.jpg", "uploads/{me}/x.jpg", "covers/{me}/../x.jpg", "covers/x.jpg"} {
		if _, err = start("", path); apperr.Fields(err)["cover_path"] == "" {
			t.Fatalf("cover %q: %v", path, err)
		}
	}
	if _, err = start("12-34", ""); apperr.Fields(err)["isbn"] == "" {
		t.Fatalf("bad ISBN: %v", err)
	}
}
