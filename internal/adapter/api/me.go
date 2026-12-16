package api

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
)

func (s *Server) meRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me", s.getMe)
	mux.HandleFunc("POST /api/v1/me", s.onboard)
	mux.HandleFunc("PATCH /api/v1/me", s.updateMe)
	mux.HandleFunc("PUT /api/v1/me/avatar", s.setAvatar)
	mux.HandleFunc("DELETE /api/v1/me/avatar", s.removeAvatar)
	mux.HandleFunc("GET /api/v1/me/saved", s.saved)
	mux.HandleFunc("GET /api/v1/me/following", s.following)
	mux.HandleFunc("GET /api/v1/me/slop-reasons", s.slopReasons)
	mux.HandleFunc("GET /api/v1/handles/{handle}", s.checkHandle)
	mux.HandleFunc("GET /api/v1/colors", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string][]string{"colors": users.Colors})
	})
}

// Me is the signed-in person with "Your standing": only they ever see these fields.
type Me struct {
	ID string `json:"id"` // never changes, unlike the handle
	Person
	Theme       string   `json:"theme"` // light, dark or system
	Bio         string   `json:"bio"`
	InvitedBy   *Person  `json:"invited_by"`
	Provider    string   `json:"provider"`
	Unread      bool     `json:"unread"` // the dot on the bell
	Standing    Standing `json:"standing"`
	NotifyPrefs Prefs    `json:"notification_settings"`
}

type Standing struct {
	Probation   *Probation `json:"probation"` // null when off probation
	Trust       string     `json:"trust"`     // Rebuilding, Steady or Trusted
	PostsLeft   int        `json:"posts_left"`
	PostsLimit  int        `json:"posts_limit"`
	InvitesLeft int        `json:"invites_left"`
}

// Probation is progress toward leaving it: all four checks, or the slow route.
type Probation struct {
	People       int  `json:"people"`         // members who valued your kukis, 3 needed
	Posts        int  `json:"posts"`          // across how many kukis, 2 needed
	Folded       bool `json:"folded"`         // a kuki of yours is folded
	DaysLeft     int  `json:"days_left"`      // until a week since your first kuki
	SlowPosts    int  `json:"slow_posts"`     // slow route: 5 kukis needed
	SlowDaysLeft int  `json:"slow_days_left"` // slow route: until 30 days since your first kuki
}

type Prefs struct {
	Reactions bool `json:"reactions"`
	Follows   bool `json:"follows"`
	NewTracks bool `json:"new_tracks"`
}

// Onboarding is the 403 before the profile exists, with what the sign-in told us to prefill it.
type Onboarding struct {
	errBody
	Provider      string `json:"provider"`
	SuggestedName string `json:"suggested_name,omitempty"`
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	if a := actor(r); a != nil && userFrom(r.Context()) == nil {
		o := Onboarding{Provider: a.Provider, SuggestedName: a.Name}
		o.Error.Code, o.Error.Message = "onboarding_required", "Pick a handle first."
		writeJSON(w, http.StatusForbidden, o)
		return
	}
	u := s.me(w, r)
	if u == nil {
