package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

// Reads are book clubs: a host reads a book with members one chapter at a time, each on their own track.
func (s *Server) clubRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/reads", s.reads)
	mux.HandleFunc("POST /api/v1/reads", s.startRead)
	mux.HandleFunc("GET /api/v1/reads/{slug}", s.read)
	mux.HandleFunc("GET /api/v1/reads/{slug}/chapters/{n}", s.chapter)
	mux.HandleFunc("PUT /api/v1/reads/{slug}/chapters", s.editChapters)
	mux.HandleFunc("POST /api/v1/reads/{slug}/requests", s.askToJoin)
	mux.HandleFunc("POST /api/v1/reads/{slug}/requests/{user}/approve", s.hostDo(s.Clubs.Approve))
	mux.HandleFunc("POST /api/v1/reads/{slug}/requests/{user}/decline", s.hostDo(s.Clubs.Decline))
	mux.HandleFunc("DELETE /api/v1/reads/{slug}/members/{user}", s.hostDo(s.Clubs.Remove))
	mux.HandleFunc("POST /api/v1/reads/{slug}/leave", s.readDo(s.Clubs.Leave))
	mux.HandleFunc("POST /api/v1/reads/{slug}/end", s.readDo(s.Clubs.End))
	mux.HandleFunc("GET /api/v1/me/hosting", s.mayHost)
	mux.HandleFunc("GET /api/v1/books/{isbn}", s.book)
}

const dateOnly = "2006-01-02"

type Read struct {
	ID       string  `json:"id"`
	Slug     string  `json:"slug"`
	Title    string  `json:"title"`
	Authors  string  `json:"authors"`
	ISBN     *string `json:"isbn"`
	CoverURL *string `json:"cover_url"` // null: the app draws a cover from the title
	StartsOn string  `json:"starts_on"`
	EndsOn   string  `json:"ends_on"`
	PaceDays int     `json:"pace_days"`
	Cap      int     `json:"cap"`
	Chapters int     `json:"chapters"`
	Current  int     `json:"current"` // the chapter of this pace; 0 before the start
	Members  int     `json:"members"`
	State    string  `json:"state"` // the viewer's: host, member, pending, closed, full or none
	ShareURL string  `json:"share_url"`
}

func (s *Server) readOf(c clubs.Club, chapters, current, members int, state string) Read {
	return Read{ID: c.ID, Slug: c.Slug, Title: c.Title, Authors: c.Authors, ISBN: c.Isbn, CoverURL: s.mediaURL(c.CoverPath),
		StartsOn: c.StartsOn.Format(dateOnly), EndsOn: c.EndsOn(chapters).Format(dateOnly), PaceDays: int(c.PaceDays),
		Cap: int(c.Cap), Chapters: chapters, Current: current, Members: members, State: state, ShareURL: s.Cfg.PublicURL() + "/reads/" + c.Slug}
}

func (s *Server) clubPerson(p clubs.Person) Person {
	return s.person(p.ID, p.Handle, p.Name, p.Color, p.Avatar)
}

type ReadItem struct {
	Read
	Host Person `json:"host"`
}

// reads is the Reads screen: reads that take requests and have places left.
func (s *Server) reads(w http.ResponseWriter, r *http.Request) {
	soon, underway, err := s.Clubs.List(r.Context(), actor(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list := func(in []clubs.ListItem) []ReadItem {
		out := []ReadItem{}
		for _, it := range in {
			out = append(out, ReadItem{s.readOf(it.Club, it.Chapters, it.Current, it.Members, it.State), s.clubPerson(it.Host)})
		}
		return out
	}
	writeJSON(w, http.StatusOK, map[string][]ReadItem{"soon": list(soon), "underway": list(underway)})
}

type Chapter struct {
	ID      string `json:"id"`
	N       int    `json:"n"`
	Title   string `json:"title"`
	OpensOn string `json:"opens_on"`
	Open    bool   `json:"open"`
	Kukis   int    `json:"kukis"`
	Readers int    `json:"readers"`
}

func chapterOf(c clubs.ChapterInfo) Chapter {
	return Chapter{c.ID, c.N, c.Title, c.OpensOn.Format(dateOnly), c.Open, c.Kukis, c.Readers}
}

type ReadPage struct {
	Read
	Question string    `json:"question"` // the host asks it of people who want to join
	Host     *Person   `json:"host"`     // null when the host deleted their account
	Ended    bool      `json:"ended"`
	Track    *TrackRef `json:"track"` // the viewer's club track, for the host and members
	List     []Chapter `json:"chapter_list"`
	// The host's only:
	Requests []JoinRequest `json:"requests,omitempty"`
	People   []ClubMember  `json:"people,omitempty"`
}

type JoinRequest struct {
	Person
	UserID    string    `json:"user_id"`
	Answer    string    `json:"answer"`
	TrackName string    `json:"track_name"`
	Again     bool      `json:"again"` // declined once before: a second no is final
	At        time.Time `json:"at"`
}

type ClubMember struct {
	Person
	UserID   string    `json:"user_id"`
	Track    TrackRef  `json:"track"`
	JoinedAt time.Time `json:"joined_at"`
	Host     bool      `json:"host"`
}

func (s *Server) read(w http.ResponseWriter, r *http.Request) {
	pg, err := s.Clubs.Get(r.Context(), actor(r), r.PathValue("slug"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.readPage(pg))
}

func (s *Server) readPage(pg *clubs.Page) ReadPage {
	out := ReadPage{Read: s.readOf(pg.Club, len(pg.Chapters), pg.Current, pg.Members, pg.State), Question: pg.Club.Question,
		Ended: pg.Ended(), List: []Chapter{}}
	if pg.Host != nil {
		h := s.clubPerson(*pg.Host)
		out.Host = &h
	}
	if pg.Track != nil {
		out.Track = &TrackRef{ID: pg.Track.ID, Slug: pg.Track.Slug}
	}
	for _, c := range pg.Chapters {
		out.List = append(out.List, chapterOf(c))
	}
	if pg.State == clubs.StateHost {
		out.Requests, out.People = []JoinRequest{}, []ClubMember{}
		for _, q := range pg.Requests {
			out.Requests = append(out.Requests, JoinRequest{s.clubPerson(q.Person), q.ID, q.Answer, q.TrackName, q.Again, q.At})
		}
		for _, m := range pg.People {
			out.People = append(out.People, ClubMember{s.clubPerson(m.Person), m.ID, TrackRef{Slug: m.TrackSlug, Title: m.TrackTitle}, m.JoinedAt, m.Host})
		}
	}
	return out
}

type ChapterPage struct {
	Read    ReadPage `json:"read"`
	Chapter Chapter  `json:"chapter"`
	Prev    *Chapter `json:"prev_chapter"`
	Next    *Chapter `json:"next_chapter"`
	StepID  string   `json:"step_id"` // the viewer's step for this chapter, to post a kuki on it; empty for non-members
	Page[Card]
}

// chapter is one chapter of a read and a page of its kukis, newest first.
func (s *Server) chapter(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		s.fail(w, r, apperr.ErrNotFound)
		return
	}
	cp, err := s.Clubs.Chapter(ctx, actor(r), r.PathValue("slug"), n)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	at, id := time.Now().Add(time.Hour), "~"
	if c := r.URL.Query().Get("cursor"); c != "" {
		if at, id, err = posts.DecodeCursor(c); err != nil {
			s.fail(w, r, apperr.Invalid("cursor", "Bad cursor"))
			return
		}
	}
	rows, err := s.Clubs.Kukis(ctx, cp.Chapter.ID, at, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := ChapterPage{Read: s.readPage(cp.Page), Chapter: chapterOf(cp.Chapter), StepID: cp.StepID, Page: Page[Card]{Items: []Card{}}}
	if cp.Prev != nil {
		c := chapterOf(*cp.Prev)
		out.Prev = &c
	}
	if cp.Next != nil {
		c := chapterOf(*cp.Next)
		out.Next = &c
	}
	for _, k := range rows {
		out.Items = append(out.Items, Card{ID: k.Post.ID, Title: k.Post.Title, Author: s.person(k.User.ID, k.User.Handle, k.User.DisplayName, k.User.Color, k.User.AvatarPath),
			Track: TrackRef{k.Post.TrackID, k.TrackSlug, k.TrackTitle}, CreatedAt: k.Post.CreatedAt, HTML: k.BodyHtml, Folded: k.Post.Folded,
			ShareURL: s.Cfg.PublicURL() + "/p/" + k.Post.Slug})
	}
	if len(rows) == clubs.KukiPageSize {
		last := rows[len(rows)-1].Post
		out.Page.Next = posts.EncodeCursor(last.CreatedAt, last.ID)
	}
	if err := s.decorate(r, out.Items); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// startRead opens a read hosted by the viewer, who becomes its first member. It is multipart, for the cover.
func (s *Server) startRead(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxBytes+64<<10)
	if err := r.ParseMultipartForm(media.MaxBytes + 64<<10); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.fail(w, r, err)
			return
		}
		s.fail(w, r, apperr.Invalid("body", "Send the read as a multipart/form-data form"))
		return
	}
	f := r.MultipartForm.Value
	get := func(k string) string {
		if v := f[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	in := clubs.StartInput{Title: get("title"), Authors: get("authors"), ISBN: get("isbn"), Question: get("question"),
		Chapters: f["chapters"], Topics: f["topics"], TrackName: get("track_name")}
	in.PaceDays, _ = strconv.Atoi(get("pace_days"))
	if get("starts_on") != "" {
		var err error
		if in.StartsOn, err = time.Parse(dateOnly, get("starts_on")); err != nil {
			s.fail(w, r, apperr.Invalid("starts_on", "Give the start day as YYYY-MM-DD"))
			return
		}
	}
	if file, _, err := r.FormFile("cover"); err == nil {
		defer file.Close()
		in.Cover = file
	}
	c, err := s.Clubs.Start(r.Context(), actor(r), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pg, err := s.Clubs.Get(r.Context(), actor(r), c.Slug)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.readPage(pg))
}

// mayHost says whether the viewer can start a read now, and why not.
func (s *Server) mayHost(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	cp, busy, err := s.Clubs.MayHost(r.Context(), actor(r))
	type Busy struct {
		Title  string `json:"title"`
		EndsOn string `json:"ends_on"`
	}
	out := struct {
		MayHost bool   `json:"may_host"`
		Cap     int    `json:"cap"`
		Reason  string `json:"reason,omitempty"` // probation, trust or busy
		Busy    *Busy  `json:"busy,omitempty"`
	}{MayHost: err == nil, Cap: cp}
	switch {
	case errors.Is(err, clubs.ErrHostProbation):
		out.Reason = "probation"
	case errors.Is(err, clubs.ErrHostTrust):
		out.Reason = "trust"
	case errors.Is(err, clubs.ErrHostBusy):
		out.Reason, out.Busy = "busy", &Busy{busy.Title, busy.EndsOn.Format(dateOnly)}
	case err != nil:
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// book is what Open Library knows about an ISBN, to fill the Start a read form.
func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	b, err := s.Clubs.Lookup(r.Context(), r.PathValue("isbn"))
	if err != nil {
		if !errors.Is(err, apperr.ErrNotFound) && apperr.Fields(err) == nil {
			writeErr(w, http.StatusBadGateway, "unavailable", "Open Library didn't answer. Fill in the book, or try again later.", "")
			return
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"isbn": b.ISBN, "title": b.Title, "authors": strings.Join(b.Authors, ", "),
		"chapters": append([]string{}, b.Chapters...), "cover_url": b.CoverURL})
}

func (s *Server) askToJoin(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Answer    string `json:"answer"`
		TrackName string `json:"track_name"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Clubs.Request(r.Context(), actor(r), r.PathValue("slug"), in.Answer, in.TrackName); err != nil {
		s.fail(w, r, err)
		return
	}
	s.read(w, r)
}

// hostDo runs approve, decline or remove on the path's {user} and answers with the read as the viewer now sees it.
func (s *Server) hostDo(do func(ctx context.Context, a *auth.Actor, slug, userID string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.me(w, r) == nil {
			return
		}
		if err := do(r.Context(), actor(r), r.PathValue("slug"), r.PathValue("user")); err != nil {
			s.fail(w, r, err)
			return
		}
		s.read(w, r)
	}
}

// readDo runs leave or end on the read and answers with the read as the viewer now sees it.
func (s *Server) readDo(do func(ctx context.Context, a *auth.Actor, slug string) error) http.HandlerFunc {
	return s.hostDo(func(ctx context.Context, a *auth.Actor, slug, _ string) error { return do(ctx, a, slug) })
}

// editChapters renames, adds and removes chapters; every member's track follows.
func (s *Server) editChapters(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Chapters []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"chapters"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	var edits []clubs.ChapterEdit
	for _, c := range in.Chapters {
		edits = append(edits, clubs.ChapterEdit{ID: c.ID, Title: c.Title})
	}
	if err := s.Clubs.EditChapters(r.Context(), actor(r), r.PathValue("slug"), edits); err != nil {
		s.fail(w, r, err)
		return
	}
	s.read(w, r)
}
