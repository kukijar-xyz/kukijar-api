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
