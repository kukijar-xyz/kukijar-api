package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/follows"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

func (s *Server) trackRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/users/{handle}/tracks/{slug}/rss.xml", s.trackRSS)
	mux.HandleFunc("GET /api/v1/users/{handle}", s.profile)
	mux.HandleFunc("PUT /api/v1/users/{handle}/follows", s.setFollows)
	mux.HandleFunc("GET /api/v1/users/{handle}/tracks/{slug}", s.trackPage)
	mux.HandleFunc("POST /api/v1/tracks", s.createTrack)
	mux.HandleFunc("PUT /api/v1/tracks/{id}", s.updateTrack)
	mux.HandleFunc("PUT /api/v1/tracks/{id}/status", s.trackStatus)
	mux.HandleFunc("GET /api/v1/tracks/{id}/followers", s.followers)
	mux.HandleFunc("PUT /api/v1/tracks/{id}/follow", s.follow(true))
	mux.HandleFunc("DELETE /api/v1/tracks/{id}/follow", s.follow(false))
	mux.HandleFunc("GET /api/v1/slugs/{slug}", s.checkSlug)
}

type Profile struct {
	Person
	Indexable bool           `json:"indexable"`
	Bio       string         `json:"bio"`
	InvitedBy *Person        `json:"invited_by"`
	JoinedAt  time.Time      `json:"joined_at"`
	FirstPost *time.Time     `json:"first_post_at"` // null before their first kuki
	IsMe      bool           `json:"is_me"`
	Tracks    []TrackSummary `json:"tracks"`
	Follow    FollowState    `json:"follow"` // what the viewer follows of this person
}

type TrackSummary struct {
	TrackRef
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Topics      []string  `json:"topics"`
	CreatedAt   time.Time `json:"created_at"`
	LatestHTML  string    `json:"latest_html"` // first chunk of the newest kuki
	RecentPosts int       `json:"recent_posts"`
	Activity    Activity  `json:"activity"`
	Club        bool      `json:"club"` // a book club track
}

// FollowState: all of a person's tracks, or the listed ones, or (all false, empty) none.
type FollowState struct {
	All    bool     `json:"all"`
	Tracks []string `json:"tracks"`
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := s.Users.ByHandle(ctx, r.PathValue("handle"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	me := userFrom(ctx)
	out := Profile{Person: s.person(u.ID, u.Handle, u.DisplayName, u.Color, u.AvatarPath), Bio: u.Bio, JoinedAt: u.CreatedAt,
		IsMe: me != nil && me.ID == u.ID, Tracks: []TrackSummary{}}
	if u.InvitedBy != nil {
		inv, err := s.Users.Get(ctx, *u.InvitedBy)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p := s.person(inv.ID, inv.Handle, inv.DisplayName, inv.Color, inv.AvatarPath)
		out.InvitedBy = &p
	}
	rows, err := s.Tracks.ByOwner(ctx, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Indexable = !u.Probation && len(rows) > 0
	for _, t := range rows {
		out.Tracks = append(out.Tracks, TrackSummary{TrackRef{t.ID, t.Slug, t.Title}, t.Description, t.Status, topics(t.Topics),
			t.CreatedAt, t.LatestHtml, int(t.RecentPosts), activity(t.Weeks), t.Club})
		if t.FirstPostAt != nil && (out.FirstPost == nil || t.FirstPostAt.Before(*out.FirstPost)) {
			out.FirstPost = t.FirstPostAt
		}
	}
	st, err := s.Follows.Of(ctx, actor(r), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Follow = followState(st)
	writeJSON(w, http.StatusOK, out)
}

func followState(st follows.State) FollowState {
	out := FollowState{All: st.All, Tracks: st.Tracks}
	if out.Tracks == nil {
		out.Tracks = []string{}
	}
	return out
}

// setFollows saves the profile picker: {"all": true}, {"tracks": [ids]}, or neither to unfollow.
func (s *Server) setFollows(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in FollowState
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.Users.ByHandle(r.Context(), r.PathValue("handle"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	st := follows.State{All: in.All}
	if !in.All {
		st.Tracks = in.Tracks
	}
	if err := s.Follows.Set(r.Context(), actor(r), u.ID, st); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, followState(st))
}

type TrackPage struct {
	Indexable bool        `json:"indexable"`
	Track     TrackDetail `json:"track"`
	Owner     Person      `json:"owner"`
	IsOwner   bool        `json:"is_owner"`
	Following bool        `json:"following"`
	Followers *int        `json:"followers"`      // the owner only; nobody else ever sees follower counts
	Club      *ClubRef    `json:"club,omitempty"` // the read a book club track belongs to
	Page[Card]
}

type ClubRef struct {
	Slug     string  `json:"slug"`
	Title    string  `json:"title"`
	CoverURL *string `json:"cover_url"`
}

type TrackDetail struct {
	TrackRef
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Topics      []string  `json:"topics"`
	CreatedAt   time.Time `json:"created_at"`
}

// trackPage is a track and a page of its kukis, newest first.
func (s *Server) trackPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := s.Tracks.BySlug(ctx, r.PathValue("handle"), r.PathValue("slug"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	owner, err := s.Users.Get(ctx, t.OwnerID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cards, next, err := s.Posts.ByTrack(ctx, t.ID, r.URL.Query().Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	me := userFrom(ctx)
	out := TrackPage{Indexable: !owner.Probation,
		Track: TrackDetail{TrackRef{t.ID, t.Slug, t.Title}, t.Description, t.Status, topics(t.Topics), t.CreatedAt},
		Owner: s.person(owner.ID, owner.Handle, owner.DisplayName, owner.Color, owner.AvatarPath), IsOwner: me != nil && me.ID == owner.ID,
		Page: Page[Card]{Items: s.trackCards(cards, TrackRef{t.ID, t.Slug, t.Title}), Next: next}}
	if out.IsOwner {
		f, err := s.Follows.TrackFollowers(ctx, actor(r), owner.ID, t.ID, 0) // the count only
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out.Followers = &f.Total
	}
	st, err := s.Follows.Of(ctx, actor(r), owner.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out.Following = st.Follows(t.ID)
	if t.Club {
		if err := s.clubTrack(r, t.ID, &out); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.decorate(r, out.Items); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// clubTrack names the read and labels each kuki with its chapter: a club track's steps are its chapters.
func (s *Server) clubTrack(r *http.Request, trackID string, out *TrackPage) error {
	c, err := s.Clubs.OfTrack(r.Context(), trackID)
	if err != nil {
		return err
	}
	out.Club = &ClubRef{c.Slug, c.Title, s.mediaURL(c.CoverPath)}
	steps, err := s.Roadmaps.Steps(r.Context(), trackID)
	chapters := map[string]*ChapterRef{}
	for _, st := range steps {
		chapters[st.ID] = &ChapterRef{st.Position, st.Title}
	}
	for i, c := range out.Items {
		if c.stepID != nil {
			out.Items[i].Chapter = chapters[*c.stepID]
		}
	}
	return err
}

func (s *Server) trackCards(cards []posts.Card, t TrackRef) []Card {
	out := []Card{}
	for _, c := range cards {
		out = append(out, Card{ID: c.Post.ID, Title: c.Post.Title, Author: s.person(c.Author.ID, c.Author.Handle, c.Author.DisplayName, c.Author.Color, c.Author.AvatarPath),
			Track: t, CreatedAt: c.Post.CreatedAt, HTML: c.FirstHTML, Folded: c.Post.Folded, ShareURL: s.Cfg.PublicURL() + "/p/" + c.Post.Slug, stepID: c.Post.StepID})
	}
	return out
}

type TrackInput struct {
	Title       string   `json:"title"`
	Slug        string   `json:"slug"` // create only; empty makes one from the title
	Description string   `json:"description"`
	Topics      []string `json:"topics"` // up to 3 names
}

func (s *Server) createTrack(w http.ResponseWriter, r *http.Request) {
	me := s.me(w, r)
	if me == nil {
		return
	}
	var in TrackInput
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.Tracks.Create(r.Context(), actor(r), tracks.CreateInput{Title: in.Title, Slug: in.Slug, Description: in.Description, Topics: in.Topics})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeTrack(w, r, http.StatusCreated, me.Handle, t.Slug)
}

// updateTrack replaces title, description and topics; the link (slug) never changes.
func (s *Server) updateTrack(w http.ResponseWriter, r *http.Request) {
	me := s.me(w, r)
	if me == nil {
		return
	}
	var in TrackInput
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.Tracks.Owned(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Slug != "" && in.Slug != t.Slug {
		s.fail(w, r, apperr.Invalid("slug", "A track's link can't change"))
		return
	}
	err = s.Tracks.Update(r.Context(), actor(r), t.ID, tracks.CreateInput{Title: in.Title, Description: in.Description, Topics: in.Topics})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeTrack(w, r, http.StatusOK, me.Handle, t.Slug)
}

func (s *Server) writeTrack(w http.ResponseWriter, r *http.Request, status int, handle, slug string) {
	t, err := s.Tracks.BySlug(r.Context(), handle, slug)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, TrackDetail{TrackRef{t.ID, t.Slug, t.Title}, t.Description, t.Status, topics(t.Topics), t.CreatedAt})
}

// trackStatus sets active, paused or completed.
func (s *Server) trackStatus(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Tracks.SetStatus(r.Context(), actor(r), r.PathValue("id"), in.Status); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": in.Status})
}

type Followers struct {
	Total     int        `json:"total"`
	AllTracks int        `json:"all_tracks"` // of total, following every track of the owner
	People    []Follower `json:"people"`
}

type Follower struct {
	Person
	AllTracks  bool      `json:"all_tracks"`
	FollowedAt time.Time `json:"followed_at"`
}

// followers lists a track's followers for its owner only, newest first.
func (s *Server) followers(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	t, err := s.Tracks.Owned(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// shortcut: newest 500 only, like the web page; page them if a track ever gets more followers
	f, err := s.Follows.TrackFollowers(r.Context(), actor(r), t.OwnerID, t.ID, 500)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := Followers{Total: f.Total, AllTracks: f.AllTracks, People: []Follower{}}
	for _, p := range f.People {
		out.People = append(out.People, Follower{s.person(p.ID, p.Handle, p.DisplayName, p.Color, p.AvatarPath), p.AllTracks, p.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) follow(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.me(w, r) == nil {
			return
		}
		if err := s.Follows.Toggle(r.Context(), actor(r), r.PathValue("id"), on); err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"following": on})
	}
}

// checkSlug is the live check under a new track's Link field.
func (s *Server) checkSlug(w http.ResponseWriter, r *http.Request) {
	me := s.me(w, r)
	if me == nil {
		return
	}
	err := s.Tracks.CheckSlug(r.Context(), me.ID, r.PathValue("slug"))
	var ve *apperr.ValidationError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, Availability{Available: true})
	case errors.As(err, &ve):
		writeJSON(w, http.StatusOK, Availability{Message: ve.Msg})
	default:
		s.fail(w, r, err)
	}
}
