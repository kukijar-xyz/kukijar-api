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
	Person
	Theme       string    `json:"theme"` // light, dark or system
	Bio         string    `json:"bio"`
	InvitedBy   *Person   `json:"invited_by"`
	Provider    string    `json:"provider"`
	Unread      bool      `json:"unread"` // the dot on the bell
	Standing    Standing  `json:"standing"`
	NotifyPrefs Prefs     `json:"notification_settings"`
	Tracks      []MyTrack `json:"tracks"` // active first
}

type MyTrack struct {
	ID    string `json:"id"`
	Title string `json:"title"`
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
		return
	}
	s.writeMe(w, r, http.StatusOK, u)
}

func (s *Server) writeMe(w http.ResponseWriter, r *http.Request, status int, u *users.User) {
	ctx := r.Context()
	_, trust := users.TrustLevel(u.Trust)
	m := Me{Person: s.person(u.ID, u.Handle, u.DisplayName, u.Color, u.AvatarPath), Theme: u.Theme, Bio: u.Bio, Provider: actor(r).Provider,
		Standing:    Standing{Trust: trust, InvitesLeft: int(u.InvitesLeft)},
		NotifyPrefs: Prefs{u.NotifyReactions, u.NotifyFollows, u.NotifyNewTracks}, Tracks: []MyTrack{}}
	var err error
	if u.InvitedBy != nil {
		inv, err := s.Users.Get(ctx, *u.InvitedBy)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p := s.person(inv.ID, inv.Handle, inv.DisplayName, inv.Color, inv.AvatarPath)
		m.InvitedBy = &p
	}
	if m.Standing.PostsLeft, m.Standing.PostsLimit, err = s.Posts.Allowance(ctx, actor(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	if u.Probation {
		p, err := s.Users.Probation(ctx, u.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		m.Standing.Probation = &Probation{p.People, p.Posts, p.Folded, p.DaysLeft, p.SlowPosts, p.SlowDaysLeft}
	}
	if m.Unread, err = s.Notifications.HasUnseen(ctx, u.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	tracks, err := s.Tracks.ByOwner(ctx, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, t := range tracks {
		m.Tracks = append(m.Tracks, MyTrack{t.ID, t.Title})
	}
	writeJSON(w, status, m)
}

// onboard creates the profile after the first sign-in. Calling it again returns the existing one.
func (s *Server) onboard(w http.ResponseWriter, r *http.Request) {
	if actor(r) == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
		return
	}
	var in struct {
		Handle      string `json:"handle"`
		DisplayName string `json:"display_name"`
		Color       string `json:"color"` // one of GET /colors; empty picks one at random
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.Users.Onboard(r.Context(), actor(r), users.OnboardInput{Handle: in.Handle, DisplayName: in.DisplayName, Color: in.Color})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeMe(w, r, http.StatusCreated, u)
}

// updateMe changes any of display name, bio, color and theme; fields left out keep their value.
func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	u := s.me(w, r)
	if u == nil {
		return
	}
	var in struct {
		DisplayName *string `json:"display_name"`
		Bio         *string `json:"bio"`
		Color       *string `json:"color"`
		Theme       *string `json:"theme"`
	}
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Theme != nil {
		if err := s.Users.SetTheme(r.Context(), actor(r), *in.Theme); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	p := users.ProfileInput{DisplayName: u.DisplayName, Bio: u.Bio, Color: u.Color}
	for dst, src := range map[*string]*string{&p.DisplayName: in.DisplayName, &p.Bio: in.Bio, &p.Color: in.Color} {
		if src != nil {
			*dst = *src
		}
	}
	u, err := s.Users.UpdateProfile(r.Context(), actor(r), p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeMe(w, r, http.StatusOK, u)
}

// setAvatar takes one multipart "photo" field, streamed straight to the service.
func (s *Server) setAvatar(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	part, err := filePart(w, r, "photo")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	path, err := s.Media.Avatar(r.Context(), actor(r), part)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]*string{"photo_url": s.mediaURL(&path)})
}

func (s *Server) removeAvatar(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	if err := s.Media.RemoveAvatar(r.Context(), actor(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// filePart finds the named field in a multipart upload of at most 5 MB.
func filePart(w http.ResponseWriter, r *http.Request, name string) (io.Reader, error) {
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxBytes+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, apperr.Invalid(name, "Send the image as a multipart/form-data upload")
	}
	for {
		part, err := mr.NextPart()
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, err
		}
		if err != nil {
			return nil, apperr.Invalid(name, "No "+name+" field in the upload")
		}
		if part.FormName() == name {
			return part, nil
		}
	}
}

func (s *Server) saved(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	items, next, err := s.Feed.Saved(r.Context(), actor(r), r.URL.Query().Get("cursor"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeCards(w, r, s.feedCards(items), next)
}

func (s *Server) writeCards(w http.ResponseWriter, r *http.Request, cards []Card, next string) {
	if err := s.decorate(r, cards); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, Page[Card]{Items: cards, Next: next})
}

type FollowedTrack struct {
	TrackRef
	Status string `json:"status"`
	Owner  Person `json:"owner"`
}

func (s *Server) following(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	list, err := s.followed(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]FollowedTrack{"tracks": list})
}

func (s *Server) followed(r *http.Request) ([]FollowedTrack, error) {
	rows, err := s.Follows.Followed(r.Context(), actor(r))
	out := []FollowedTrack{}
	for _, t := range rows {
		out = append(out, FollowedTrack{TrackRef{t.ID, t.Slug, t.Title}, t.Status, s.person(t.OwnerID, t.Handle, t.DisplayName, t.Color, nil)})
	}
	return out, err
}

type SlopGroup struct {
	PostID   string       `json:"post_id"`
	PostHTML string       `json:"post_html"`
	Track    string       `json:"track_title"`
	Folded   bool         `json:"folded"`
	PostedAt time.Time    `json:"posted_at"`
	Reasons  []SlopReason `json:"reasons"`
}

type SlopReason struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// slopReasons lists every Slop reason on the viewer's own kukis; only they and moderators see them.
func (s *Server) slopReasons(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	groups, err := s.Reactions.MySlopReasons(r.Context(), actor(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []SlopGroup{}
	for _, g := range groups {
		sg := SlopGroup{g.PostID, g.PostHTML, g.Track, g.Folded, g.PostedAt, []SlopReason{}}
		for _, re := range g.Reasons {
			sg.Reasons = append(sg.Reasons, SlopReason{re.Text, re.At})
		}
		out = append(out, sg)
	}
	writeJSON(w, http.StatusOK, map[string][]SlopGroup{"posts": out})
}

// checkHandle is the live check under the handle field during onboarding.
func (s *Server) checkHandle(w http.ResponseWriter, r *http.Request) {
	err := s.Users.CheckHandle(r.Context(), r.PathValue("handle"))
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

type Availability struct {
	Available bool   `json:"available"`
	Message   string `json:"message,omitempty"`
}
