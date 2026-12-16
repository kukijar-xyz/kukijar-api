package clubs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

// Book is what Open Library knows about an edition. Any field can be empty.
type Book struct {
	ISBN     string
	Title    string
	Authors  []string
	Chapters []string
	CoverURL string // medium size, for the Start a read preview
}

// library is Open Library: free, no key. The URLs are fields so tests can use a fake server.
type library struct {
	api, covers string
	c           *http.Client
}

var openLibrary = library{api: "https://openlibrary.org", covers: "https://covers.openlibrary.org", c: &http.Client{}}

var libraryTimeout = 5 * time.Second // a var so tests can shorten it

var isbnRe = regexp.MustCompile(`^(\d{9}[\dX]|\d{13})$`)

// NormISBN removes spaces and dashes and accepts 10 or 13 digits (an ISBN-10 can end in X).
func NormISBN(s string) (string, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
	if !isbnRe.MatchString(s) {
		return "", apperr.Invalid("isbn", "An ISBN has 10 or 13 digits")
	}
	return s, nil
}

// Lookup asks Open Library for the book with this ISBN. Not found is apperr.ErrNotFound.
func (s *Service) Lookup(ctx context.Context, isbn string) (*Book, error) {
	isbn, err := NormISBN(isbn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, libraryTimeout)
	defer cancel()
	l := s.lib
	type key struct {
		Key string `json:"key"`
	}
	var ed struct {
		Title   string `json:"title"`
		Authors []key  `json:"authors"`
		Works   []key  `json:"works"`
		TOC     []struct {
			Level int    `json:"level"`
			Title string `json:"title"`
		} `json:"table_of_contents"`
	}
	if err := l.getJSON(ctx, "/isbn/"+isbn+".json", &ed); err != nil {
		return nil, err
	}
	b := &Book{ISBN: isbn, Title: strings.TrimSpace(ed.Title)}
	if len(ed.Authors) == 0 && len(ed.Works) > 0 && strings.HasPrefix(ed.Works[0].Key, "/works/") { // many editions name them only on the work
		var work struct {
			Authors []struct {
				Author key `json:"author"`
			} `json:"authors"`
		}
		if l.getJSON(ctx, ed.Works[0].Key+".json", &work) == nil {
			for _, a := range work.Authors {
				ed.Authors = append(ed.Authors, a.Author)
			}
		}
	}
	for _, a := range ed.Authors[:min(len(ed.Authors), 5)] {
		var au struct {
			Name string `json:"name"`
		}
		if !strings.HasPrefix(a.Key, "/authors/") || l.getJSON(ctx, a.Key+".json", &au) != nil || au.Name == "" {
			continue
		}
		b.Authors = append(b.Authors, au.Name)
	}
	for _, c := range ed.TOC {
		if t := strings.TrimSpace(c.Title); t != "" && c.Level == 0 {
			b.Chapters = append(b.Chapters, t)
		}
	}
	if res, err := l.get(ctx, l.coverURL(isbn, "M")); err == nil {
		res.Body.Close()
		b.CoverURL = l.coverURL(isbn, "M")
	}
	return b, nil
}

// cover downloads the large cover of isbn; the caller limits and checks the bytes.
func (l library) cover(ctx context.Context, isbn string) (io.ReadCloser, error) {
	res, err := l.get(ctx, l.coverURL(isbn, "L"))
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// coverURL answers 404 when there is no cover, not a blank picture.
func (l library) coverURL(isbn, size string) string {
	return l.covers + "/b/isbn/" + isbn + "-" + size + ".jpg?default=false"
}

func (l library) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := l.c.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, apperr.ErrNotFound
		}
		return nil, fmt.Errorf("open library: %s", res.Status)
	}
	return res, nil
}

func (l library) getJSON(ctx context.Context, path string, v any) error {
	res, err := l.get(ctx, l.api+path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(v); err != nil {
		return fmt.Errorf("open library %s: %w", path, err)
	}
	return nil
}
