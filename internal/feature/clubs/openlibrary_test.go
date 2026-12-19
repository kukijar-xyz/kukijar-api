package clubs

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

// fakeLibrary answers like Open Library for two books: 9781098119065 is complete, 0262033844 has no
// chapters and no cover, and its authors only on the work. Any other ISBN is not found; 9999999999 is slow and 1111111111 sends bad JSON.
func fakeLibrary(t *testing.T) library {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /isbn/9781098119065.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/books/OL1M.json", http.StatusFound)
	})
	mux.HandleFunc("GET /books/OL1M.json", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"title": "Designing Data-Intensive Applications", "authors": [{"key": "/authors/OL1A"}, {"key": "/authors/OL2A"}],
			"table_of_contents": [{"level": 0, "title": "Reliable Systems"}, {"level": 1, "title": "Faults"}, {"level": 0, "title": " "}, {"level": 0, "title": "Data Models"}]}`)
	})
	mux.HandleFunc("GET /isbn/0262033844.json", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"title": "Introduction to Algorithms", "works": [{"key": "/works/OL3W"}]}`)
	})
	mux.HandleFunc("GET /works/OL3W.json", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"authors": [{"author": {"key": "/authors/OL3A"}}]}`)
	})
	mux.HandleFunc("GET /authors/{key}", func(w http.ResponseWriter, r *http.Request) {
		names := map[string]string{"OL1A.json": "Martin Kleppmann", "OL2A.json": "Chris Riccomini", "OL3A.json": "Thomas H. Cormen"}
		io.WriteString(w, `{"name": "`+names[r.PathValue("key")]+`"}`)
	})
	mux.HandleFunc("GET /isbn/9999999999.json", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	mux.HandleFunc("GET /isbn/1111111111.json", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"title": `) })
	mux.HandleFunc("GET /b/isbn/{file}", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.PathValue("file"), "9781098119065-") || r.URL.Query().Get("default") != "false" {
			http.NotFound(w, r)
			return
		}
		w.Write(pngBytes(800, 1200))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return library{api: srv.URL, covers: srv.URL, c: srv.Client()}
}

func TestLookup(t *testing.T) {
	ctx := context.Background()
	s := &Service{lib: fakeLibrary(t)}

	b, err := s.Lookup(ctx, "978-1-0981-1906 5")
	if err != nil {
		t.Fatal(err)
	}
	if b.ISBN != "9781098119065" || b.Title != "Designing Data-Intensive Applications" ||
		!slices.Equal(b.Authors, []string{"Martin Kleppmann", "Chris Riccomini"}) ||
		!slices.Equal(b.Chapters, []string{"Reliable Systems", "Data Models"}) || !strings.HasSuffix(b.CoverURL, "/b/isbn/9781098119065-M.jpg?default=false") {
		t.Fatalf("full match: %+v", b)
	}

	b, err = s.Lookup(ctx, "0262033844")
	if err != nil || b.Title != "Introduction to Algorithms" || len(b.Chapters) != 0 || b.CoverURL != "" || !slices.Equal(b.Authors, []string{"Thomas H. Cormen"}) {
		t.Fatalf("no chapters, no cover: %+v %v", b, err)
	}

	if _, err := s.Lookup(ctx, "9780000000002"); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
	if _, err := s.Lookup(ctx, "12345"); apperr.Fields(err)["isbn"] == "" {
		t.Fatalf("bad ISBN: %v", err)
	}
	if _, err := s.Lookup(ctx, "1111111111"); err == nil {
		t.Fatal("bad JSON: no error")
	}

	defer func(d time.Duration) { libraryTimeout = d }(libraryTimeout)
	libraryTimeout = 100 * time.Millisecond
	start := time.Now()
	if _, err := s.Lookup(ctx, "9999999999"); err == nil || time.Since(start) > time.Second {
		t.Fatalf("slow server: %v after %s", err, time.Since(start))
	}
}

type fakeCovers struct{ got []byte }

func (f *fakeCovers) Cover(_ context.Context, _ *auth.Actor, r io.Reader) (string, error) {
	f.got, _ = io.ReadAll(r)
	return "covers/x.jpg", nil
}

func TestStartCover(t *testing.T) {
	k := newClub(t)
	covers := &fakeCovers{}
	k.s.covers, k.s.lib = covers, fakeLibrary(t)
	start := func(isbn string, coverPath string) (*Club, error) {
		host := k.person()
		coverPath = strings.ReplaceAll(coverPath, "{me}", host.UserID)
		k.exec("UPDATE users SET probation = false, trust = 1.0 WHERE id = $1", host.UserID)
		covers.got = nil
		return k.s.Start(k.ctx, host, StartInput{Title: "Book", ISBN: isbn, CoverPath: coverPath, Question: "Why?", Chapters: []string{"One"},
			StartsOn: Today(), PaceDays: 7, TrackName: "Reading"})
	}

	// Open Library's cover is stored when there is no upload.
	c, err := start("978-1-0981-1906-5", "")
	if err != nil || *c.Isbn != "9781098119065" || *c.CoverPath != "covers/x.jpg" || len(covers.got) == 0 {
		t.Fatalf("open library cover: %+v %v", c, err)
	}
	// A stored cover wins over Open Library.
	if c, err = start("9781098119065", "covers/{me}/mine.jpg"); err != nil || covers.got != nil || *c.CoverPath != "covers/"+*c.HostID+"/mine.jpg" {
		t.Fatalf("stored cover: %+v %v", c, err)
	}
	// No cover anywhere is fine: the page draws one.
	if c, err = start("0262033844", ""); err != nil || c.CoverPath != nil || covers.got != nil {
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

func pngBytes(w, h int) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)))
	return buf.Bytes()
}
