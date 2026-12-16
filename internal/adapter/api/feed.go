package api

import (
	"net/http"
)

func (s *Server) feedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/feed", s.feed)
	mux.HandleFunc("GET /api/v1/feed/public", s.publicFeed)
	mux.HandleFunc("POST /api/v1/follow-prompts/{track}", s.answerPrompt)
}

type FeedPage struct {
	Page[Card]
	Following []FollowedTrack `json:"following"` // the track filter chips
	Prompts   []Prompt        `json:"prompts"`   // "X started Y. Add it to your feed?"
}

type Prompt struct {
	Track TrackRef `json:"track"`
	Owner Person   `json:"owner"`
}

// feed is the signed-in home: kukis from followed tracks, newest first; ?track= narrows it to one.
func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	items, next, err := s.Feed.Page(ctx, actor(r), q.Get("track"), q.Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := FeedPage{Page: Page[Card]{Items: s.feedCards(items), Next: next}, Prompts: []Prompt{}}
	if err := s.decorate(r, out.Items); err != nil {
		s.fail(w, r, err)
		return
	}
	if out.Following, err = s.followed(r); err != nil {
		s.fail(w, r, err)
		return
	}
	prompts, err := s.Follows.Prompts(ctx, actor(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range prompts {
		out.Prompts = append(out.Prompts, Prompt{TrackRef{p.ID, p.Slug, p.Title}, s.person(p.OwnerID, p.Handle, p.DisplayName, "", nil)})
	}
	writeJSON(w, http.StatusOK, out)
}

// publicFeed is everyone's newest kukis, for signed-out reading; ?topic= is a topic slug.
func (s *Server) publicFeed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, next, err := s.Feed.Public(r.Context(), q.Get("topic"), q.Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeCards(w, r, s.feedCards(items), next)
}

// answerPrompt adds the new track to the feed ({"add": true}) or dismisses the prompt.
func (s *Server) answerPrompt(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Add bool `json:"add"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Follows.AnswerPrompt(r.Context(), actor(r), r.PathValue("track"), in.Add); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
