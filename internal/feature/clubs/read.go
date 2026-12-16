package clubs

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
)

// The viewer's place in a read, which picks the button on its pages.
const (
	StateHost     = "host"
	StateMember   = "member"
	StatePending  = "pending"
	StateClosed   = "closed" // requests closed: the last chapter is open, the read ended, or the host can't take members
	StateFull     = "full"
	StateDeclined = "declined" // the host declined the viewer and they can't ask again yet; see Page.AskAgain
	StateNone     = "none"     // may ask to join (or sign in first)
)

type Person struct {
	ID, Handle, Name, Color string
	Avatar                  *string
}

type ChapterInfo struct {
	ID             string
	N              int
	Title          string
	OpensOn        time.Time
	Open           bool
	Kukis, Readers int
}

// TrackRef is a member's club track.
type TrackRef struct{ ID, Slug, Handle string }

type Request struct {
	Person
	Answer, TrackName string
	Again             bool // the host declined this person once
	At                time.Time
}

type Member struct {
	Person
	TrackTitle, TrackSlug string
	JoinedAt              time.Time
	Host                  bool
}

// Page is a read as its club page shows it. Requests and Members are filled for the host only.
type Page struct {
	Club     Club
	Host     *Person // nil when the host deleted their account
	Chapters []ChapterInfo
	Current  int // the chapter of this pace; 0 before the start
	Members  int
	State    string
	AskAgain time.Time // for StateDeclined: when the viewer may ask again, zero for never
	Track    *TrackRef // the viewer's, for the host and members
	Requests []Request
	People   []Member
}

func (p *Page) Ended() bool       { return p.Club.Ended(len(p.Chapters), Today()) }
func (p *Page) Full() bool        { return p.Members >= int(p.Club.Cap) }
func (p *Page) EndsOn() time.Time { return p.Club.EndsOn(len(p.Chapters)) }

// Current is the chapter whose pace runs today: the last one open, 0 before the start.
func (c Club) Current(chapters int, today time.Time) int {
	n := 0
	for n < chapters && c.IsOpen(n+1, today) {
		n++
	}
	return n
}

// Get loads the read at slug for actor (nil when signed out).
func (s *Service) Get(ctx context.Context, actor *auth.Actor, slug string) (*Page, error) {
	row, err := s.q.ClubWithHost(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	p := &Page{Club: row.Club}
	hostOK := false
	if row.Club.HostID != nil {
		p.Host = &Person{ID: *row.Club.HostID, Handle: row.HostHandle.String, Name: *row.HostName, Color: *row.HostColor, Avatar: row.HostAvatar}
		level, _ := users.TrustLevel(row.HostTrust.Float32)
		hostOK = level >= trustSteady
	}
	stats, err := s.q.ChapterStats(ctx, p.Club.ID)
	if err != nil {
		return nil, err
	}
	today := Today()
	for _, st := range stats {
		n := int(st.Position)
		p.Chapters = append(p.Chapters, ChapterInfo{ID: st.ID, N: n, Title: st.Title, OpensOn: p.Club.OpensOn(n),
			Open: p.Club.IsOpen(n, today), Kukis: int(st.Kukis), Readers: int(st.Readers)})
	}
	p.Current = p.Club.Current(len(p.Chapters), today)
	n, err := s.q.MemberCount(ctx, p.Club.ID)
	if err != nil {
		return nil, err
	}
	p.Members = int(n)

	open := hostOK && p.Club.RequestsOpen(len(p.Chapters), today)
	p.State = StateNone
	switch {
	case !open:
		p.State = StateClosed
	case p.Full():
		p.State = StateFull
	}
	if actor == nil {
		return p, nil
	}
	t, err := s.q.ViewerTrack(ctx, ViewerTrackParams{ClubID: p.Club.ID, UserID: actor.UserID})
	switch {
	case err == nil:
		p.Track, p.State = &TrackRef{ID: t.ID, Slug: t.Slug, Handle: t.Handle}, StateMember
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	default:
		r, err := s.q.GetRequest(ctx, GetRequestParams{ClubID: p.Club.ID, UserID: actor.UserID})
		switch {
		case err == nil && r.Status == "pending":
			p.State = StatePending
		case err == nil && r.Status == "declined" && open:
			if at := r.AskAgain(); at.IsZero() || time.Now().Before(at) {
				p.State, p.AskAgain = StateDeclined, at
			}
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	if p.Host == nil || p.Host.ID != actor.UserID {
		return p, nil
	}
	p.State = StateHost
	reqs, err := s.q.PendingRequests(ctx, p.Club.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range reqs {
		p.Requests = append(p.Requests, Request{Person: Person{ID: r.UserID, Handle: r.Handle, Name: r.DisplayName, Color: r.Color, Avatar: r.AvatarPath},
			Answer: deref(r.Answer), TrackName: r.TrackName, Again: r.Declines > 0, At: r.UpdatedAt})
	}
	people, err := s.q.Members(ctx, p.Club.ID)
	if err != nil {
		return nil, err
	}
	for _, m := range people {
		p.People = append(p.People, Member{Person: Person{ID: m.UserID, Handle: m.Handle, Name: m.DisplayName, Color: m.Color, Avatar: m.AvatarPath},
			TrackTitle: m.TrackTitle, TrackSlug: m.TrackSlug, JoinedAt: m.JoinedAt, Host: m.UserID == actor.UserID})
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ListItem is one read on the Reads page.
type ListItem struct {
	Club              Club
	Host              Person
	Chapters, Members int
	Current           int
	State             string // the viewer's: StateMember, StatePending or StateNone
}

// List is the Reads page: reads that take requests and have places left, in two groups.
// shortcut: no paging, as each host has one read at a time; page it when the list passes ~100.
func (s *Service) List(ctx context.Context, actor *auth.Actor) (soon, underway []ListItem, err error) {
	rows, err := s.q.OpenReads(ctx)
	if err != nil {
		return nil, nil, err
	}
	states := map[string]string{}
	if actor != nil {
		mine, err := s.q.ViewerClubs(ctx, actor.UserID)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range mine {
			if m.State == StateMember || m.State == StatePending {
				states[m.ClubID] = m.State
			}
		}
	}
	today := Today()
	for _, r := range rows {
		if level, _ := users.TrustLevel(r.HostTrust); level < trustSteady || !r.Club.RequestsOpen(int(r.Chapters), today) {
			continue
		}
		it := ListItem{Club: r.Club, Host: Person{ID: *r.Club.HostID, Handle: r.HostHandle, Name: r.HostName, Color: r.HostColor, Avatar: r.HostAvatar},
			Chapters: int(r.Chapters), Members: int(r.Members), Current: r.Club.Current(int(r.Chapters), today), State: StateNone}
		if st, ok := states[r.Club.ID]; ok {
			it.State = st
		}
		if today.Before(r.Club.StartsOn) {
			soon = append(soon, it)
		} else {
			underway = append(underway, it)
		}
	}
	return soon, underway, nil
}

// ChapterPage is one chapter of a read, with the viewer's step on it when they are in the read.
type ChapterPage struct {
	*Page
	Chapter    ChapterInfo
	Prev, Next *ChapterInfo
	StepID     string // the viewer's step for this chapter; "" for everyone else
}

// Chapter loads chapter n (1-based) of the read at slug.
func (s *Service) Chapter(ctx context.Context, actor *auth.Actor, slug string, n int) (*ChapterPage, error) {
	p, err := s.Get(ctx, actor, slug)
	if err != nil {
		return nil, err
	}
	if n < 1 || n > len(p.Chapters) {
		return nil, apperr.ErrNotFound
	}
	cp := &ChapterPage{Page: p, Chapter: p.Chapters[n-1]}
	if n > 1 {
		cp.Prev = &p.Chapters[n-2]
	}
	if n < len(p.Chapters) {
		cp.Next = &p.Chapters[n]
	}
	if p.Track != nil {
		if cp.StepID, err = s.q.MemberStep(ctx, MemberStepParams{ClubID: p.Club.ID, UserID: actor.UserID, ChapterID: &cp.Chapter.ID}); err != nil {
			return nil, err
		}
	}
	return cp, nil
}

// KukiPageSize is the number of kukis on one page of a chapter.
const KukiPageSize = 20

// Kukis lists a chapter's kukis newest first, before (beforeAt, beforeID). The caller keeps the cursor:
// clubs can't use posts' cursor helpers, because posts imports clubs.
func (s *Service) Kukis(ctx context.Context, chapterID string, beforeAt time.Time, beforeID string) ([]ChapterKukisRow, error) {
	return s.q.ChapterKukis(ctx, ChapterKukisParams{ChapterID: &chapterID, BeforeAt: beforeAt, BeforeID: beforeID, Lim: KukiPageSize})
}

// OfTrack is the read that a member's track belongs to.
func (s *Service) OfTrack(ctx context.Context, trackID string) (*Club, error) {
	c, err := s.q.ClubOfTrack(ctx, trackID)
	return &c, err
}

// OpenSteps says whether trackID is a club track and, if so, which of its steps are open chapters,
// in order. The composer offers only those: a kuki there needs an open chapter.
func (s *Service) OpenSteps(ctx context.Context, trackID string) (ids []string, club bool, err error) {
	c, err := s.q.ClubOfTrack(ctx, trackID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	rows, err := s.q.TrackChapters(ctx, trackID)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rows {
		if c.IsOpen(int(r.Position), Today()) {
			ids = append(ids, r.ID)
		}
	}
	return ids, true, nil
}
