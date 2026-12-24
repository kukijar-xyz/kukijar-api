package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/discover"
	"github.com/orkhan-huseyn/kukijar/internal/feature/feed"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

// HTML in responses (kuki chunks, excerpts) is sanitized and links images as /media/…, relative to the API host.

type Person struct {
	ID     string  `json:"id"`
	Handle string  `json:"handle"`
	Name   string  `json:"name"`
	Color  string  `json:"color"`
	Photo  *string `json:"photo_url"`
}

func (s *Server) person(id, handle, name, color string, photo *string) Person {
	return Person{ID: id, Handle: handle, Name: name, Color: color, Photo: s.mediaURL(photo)}
}

// mediaURL makes a stored path (avatars) absolute, since the app has no page to resolve it against.
func (s *Server) mediaURL(path *string) *string {
	if path == nil || *path == "" {
		return nil
	}
	u := s.Cfg.PublicURL() + storage.PublicPrefix + *path // kukijar-web serves /media/, not the API
	return &u
}

type TrackRef struct {
	ID    string `json:"id,omitempty"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

type Kind struct {
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	Label string `json:"label"`
}

// Reactions is a kuki's reaction footer: never counts, only the top kinds and a "Mostly …" line.
type Reactions struct {
	Top     []Kind  `json:"top"`
	Summary string  `json:"summary"`
	Mine    *string `json:"mine"` // the viewer's reaction kind id
}

func reactionsOf(sum reactions.Summary) Reactions {
	out := Reactions{Top: []Kind{}, Summary: sum.Text}
	for _, k := range sum.Top {
		out.Top = append(out.Top, Kind(k))
	}
	if sum.Mine != nil {
		out.Mine = &sum.Mine.ID
	}
	return out
}

// Card is a kuki in a list: its first chunk only.
type Card struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"` // "" when untitled
	Author    Person      `json:"author"`
	Track     TrackRef    `json:"track"`
	Chapter   *ChapterRef `json:"chapter,omitempty"` // a club track's kukis, on its track page
	CreatedAt time.Time   `json:"created_at"`
	HTML      string      `json:"html"`
	Folded    bool        `json:"folded"`
	SavedAt   *time.Time  `json:"saved_at,omitempty"`
	Reactions Reactions   `json:"reactions"`
	Saved     bool        `json:"saved"`
	Own       bool        `json:"own"`
	ShareURL  string      `json:"share_url"`
	stepID    *string     // for Chapter
}

func (s *Server) feedCards(items []feed.Item) []Card {
	cards := []Card{}
	for _, it := range items {
		c := Card{ID: it.Post.ID, Title: it.Post.Title, Author: s.person(it.Author.ID, it.Author.Handle, it.Author.DisplayName, it.Author.Color, it.Author.AvatarPath),
			Track: TrackRef{ID: it.Post.TrackID, Slug: it.TrackSlug, Title: it.TrackTitle}, CreatedAt: it.Post.CreatedAt,
			HTML: it.FirstHTML, Folded: it.Post.Folded, ShareURL: s.Cfg.PublicURL() + "/p/" + it.Post.Slug}
		if !it.SavedAt.IsZero() {
			c.SavedAt = &it.SavedAt
		}
		cards = append(cards, c)
	}
	return cards
}

type ChapterRef struct {
	N     int    `json:"n"`
	Title string `json:"title"`
}

// decorate fills each card's reactions, saved state and ownership in two queries.
func (s *Server) decorate(r *http.Request, cards []Card) error {
	ids := make([]string, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	sums, err := s.Reactions.Summaries(r.Context(), actor(r), ids)
	if err != nil {
		return err
	}
	saved, err := s.Saves.Among(r.Context(), actor(r), ids)
	if err != nil {
		return err
	}
	me := userFrom(r.Context())
	for i := range cards {
		cards[i].Reactions, cards[i].Saved = reactionsOf(sums[cards[i].ID]), saved[cards[i].ID]
		cards[i].Own = me != nil && me.Handle == cards[i].Author.Handle
	}
	return nil
}

// Activity is the 12-week strip: which of the last 12 weeks had a kuki, oldest first.
type Activity struct {
	Weeks  [12]bool `json:"weeks"`
	Active int      `json:"active"`
}

func activity(weeks []int32) Activity {
	sq, n := discover.Strip(weeks)
	return Activity{sq, n}
}

// topics splits the ", "-joined topic names the track queries return.
func topics(joined string) []string {
	out := []string{}
	for _, t := range strings.Split(joined, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

type Page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitempty"` // pass as ?cursor= for the next page; absent on the last
}
