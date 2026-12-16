package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/discover"
)

func (s *Server) discoverRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/explore", s.explore)
	mux.HandleFunc("GET /api/v1/search", s.search)
	mux.HandleFunc("GET /api/v1/topics", s.topics)
}

type Topic struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Learners int    `json:"learners"`
}

type Explore struct {
	Sort   string         `json:"sort"`
	Topic  *Topic         `json:"topic"`
	Tracks []ExploreTrack `json:"tracks"`
}

type ExploreTrack struct {
	TrackRef
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	Owner       Person    `json:"owner"`
	Activity    Activity  `json:"activity"`
	Posts       int       `json:"posts"`
	Saves30d    int       `json:"saves_30d"`
	SavesTotal  int       `json:"saves_total"`
	Network     int       `json:"network"`                // people the viewer follows who follow this track
	NetworkName string    `json:"network_name,omitempty"` // the first of them
	Following   bool      `json:"following"`
	LatestHTML  string    `json:"latest_html"`
	Topic       *TopicRef `json:"topic"`
}

// explore lists tracks by ?sort= (consistent, saved, network or new; the first is the default), optionally one ?topic= slug.
func (s *Server) explore(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	out := Explore{Sort: q.Get("sort"), Tracks: []ExploreTrack{}}
	if out.Sort == "" {
		out.Sort = discover.Sorts[0]
	}
	if slug := q.Get("topic"); slug != "" {
		t, err := s.Discover.Topic(ctx, slug)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Topic = &Topic{Slug: t.Slug, Name: t.Name}
	}
	slug := ""
	if out.Topic != nil {
		slug = out.Topic.Slug
	}
	rows, err := s.Discover.Explore(ctx, actor(r), out.Sort, slug)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, t := range rows {
		e := ExploreTrack{TrackRef: TrackRef{t.ID, t.Slug, t.Title}, Status: t.Status, CreatedAt: t.CreatedAt,
			Owner: s.person(t.OwnerID, t.Handle, t.DisplayName, t.Color, t.AvatarPath), Activity: activity(t.Weeks), Posts: int(t.Posts),
			Saves30d: int(t.Saves), SavesTotal: int(t.Saved), Network: int(t.Network), NetworkName: t.NetworkName, Following: t.Following, LatestHTML: t.LatestHtml}
		if t.TopicSlug != "" {
			e.Topic = &TopicRef{t.TopicSlug, t.TopicName, int(t.Others)}
		}
		out.Tracks = append(out.Tracks, e)
	}
	writeJSON(w, http.StatusOK, out)
}

type SearchResults struct {
	Tracks  []SearchTrack  `json:"tracks"`
	Topics  []Topic        `json:"topics"`
	People  []SearchPerson `json:"people"`
	Kukis   []SearchKuki   `json:"kukis"`
	Suggest []Topic        `json:"suggest"` // when nothing matches: topics to try instead
}

type SearchTrack struct {
	TrackRef
	Status    string   `json:"status"`
	Owner     Person   `json:"owner"`
	Topics    []string `json:"topics"`
	Activity  Activity `json:"activity"`
	Posts     int      `json:"posts"`
	Mine      bool     `json:"mine"`
	Following bool     `json:"following"`
}

type SearchPerson struct {
	Person
	Bio    string `json:"bio"`
	Tracks int    `json:"tracks"`
}

type SearchKuki struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"` // "" when untitled
	CreatedAt time.Time `json:"created_at"`
	Author    Person    `json:"author"`
	Track     TrackRef  `json:"track"`
	Position  int       `json:"position"` // the matching chunk
	HTML      string    `json:"html"`
}

// search looks across tracks, topics, people and kukis; ?type= (tracks, topics, people or kukis) narrows it. Signed in only, as on the web.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	q := r.URL.Query()
	res, err := s.Discover.Search(r.Context(), actor(r), q.Get("q"), q.Get("type"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := SearchResults{[]SearchTrack{}, topicList(res.Topics), []SearchPerson{}, []SearchKuki{}, topicList(res.Suggest)}
	for _, t := range res.Tracks {
		out.Tracks = append(out.Tracks, SearchTrack{TrackRef{t.ID, t.Slug, t.Title}, t.Status, s.person(t.OwnerID, t.Handle, t.DisplayName, t.Color, t.AvatarPath),
			topics(t.Topics), activity(t.Weeks), int(t.Posts), t.Mine, t.Following})
	}
	for _, p := range res.People {
		out.People = append(out.People, SearchPerson{s.person(p.ID, p.Handle, p.DisplayName, p.Color, p.AvatarPath), p.Bio, int(p.Tracks)})
	}
	for _, k := range res.Kukis {
		out.Kukis = append(out.Kukis, SearchKuki{k.ID, k.Title, k.CreatedAt, s.person(k.AuthorID, k.Handle, k.DisplayName, k.Color, k.AvatarPath),
			TrackRef{Slug: k.TrackSlug, Title: k.TrackTitle}, int(k.Position), k.BodyHtml})
	}
	writeJSON(w, http.StatusOK, out)
}

func topicList[T discover.TopTopicsRow | discover.SearchTopicsRow](rows []T) []Topic {
	out := []Topic{}
	for _, t := range rows {
		r := discover.TopTopicsRow(t)
		out = append(out, Topic{r.Slug, r.Name, int(r.Learners)})
	}
	return out
}

// topics lists the most-learned topics, for the track form's suggestions; ?limit= up to 200, default 20.
func (s *Server) topics(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		n = 20
	}
	rows, err := s.Discover.TopTopics(r.Context(), int32(min(n, 200)))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]Topic{"topics": topicList(rows)})
}
