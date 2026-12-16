package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
)

func (s *Server) notificationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notifications", s.notifications)
	mux.HandleFunc("PUT /api/v1/notifications/settings", s.notificationSettings)
}

// Notification is structured, never a sentence: the app words it from kind.
type Notification struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"` // see api/openapi.yaml
	Actors    []Actor    `json:"actors"`
	HasMore   bool       `json:"has_more"` // "and others"
	PostID    string     `json:"post_id,omitempty"`
	PostHTML  string     `json:"post_html,omitempty"` // first chunk, for the excerpt
	PostTitle string     `json:"post_title,omitempty"`
	Track     *NoteTrack `json:"track,omitempty"`
	Reason    string     `json:"reason,omitempty"` // slop
	Prompt    string     `json:"prompt,omitempty"` // new_track: open, added or dismissed
	Reactions *Reactions `json:"reactions,omitempty"`
	Trust     *TrustNote `json:"trust,omitempty"`   // trust_level
	Read      *ReadRef   `json:"read,omitempty"`    // club notices
	Chapter   int        `json:"chapter,omitempty"` // chapter_open
	New       bool       `json:"new"`               // since the last visit
	At        time.Time  `json:"at"`
}

// TrustNote is a level change: the new level (1 Rebuilding, 2 Steady, 3 Trusted), whether it went up, and why.
type TrustNote struct {
	Level int        `json:"level"`
	Up    bool       `json:"up"`
	Why   string     `json:"why,omitempty"`
	Until *time.Time `json:"until,omitempty"`
}

type ReadRef struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

type Actor struct {
	Person
	Tracks []string `json:"tracks"` // their first track titles, for follow notices
}

type NoteTrack struct {
	TrackRef
	Handle string `json:"handle"`
}

type NotificationPage struct {
	Page[Notification]
	Settings Prefs `json:"settings"`
}

// notifications lists newest first. The first page (no cursor) clears the unread dot.
func (s *Server) notifications(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	ctx, cursor := r.Context(), r.URL.Query().Get("cursor")
	seenAt := time.Now() // before listing, so nothing arriving meanwhile is marked seen unshown
	pg, err := s.Notifications.List(ctx, actor(r), cursor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var postIDs []string
	for _, it := range pg.Items {
		if it.Kind == notifications.Reaction {
			postIDs = append(postIDs, it.PostID)
		}
	}
	sums, err := s.Reactions.Summaries(ctx, nil, postIDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := NotificationPage{Page: Page[Notification]{Items: []Notification{}, Next: pg.Next},
		Settings: Prefs{pg.Prefs.Reactions, pg.Prefs.Follows, pg.Prefs.NewTracks}}
	for _, it := range pg.Items {
		n := Notification{ID: it.ID, Kind: it.Kind, Actors: []Actor{}, HasMore: it.HasMore, PostID: it.PostID, PostHTML: it.PostHTML, PostTitle: it.PostTitle,
			Reason: it.Reason, Prompt: it.Prompt, Chapter: it.Chapter, New: it.New, At: it.When}
		if it.Club != nil {
			n.Read = &ReadRef{it.Club.Slug, it.Club.Title}
		}
		for _, a := range it.Actors {
			tr := a.Tracks
			if tr == nil {
				tr = []string{}
			}
			n.Actors = append(n.Actors, Actor{s.person(a.ID, a.Handle, a.Name, a.Color, a.Photo), tr})
		}
		if it.Track != nil {
			n.Track = &NoteTrack{TrackRef{it.Track.ID, it.Track.Slug, it.Track.Title}, it.Track.Handle}
		}
		if it.Kind == notifications.Reaction {
			rx := reactionsOf(sums[it.PostID])
			rx.Mine = nil
			n.Reactions = &rx
		}
		if it.Kind == notifications.TrustLevel {
			n.Trust = &TrustNote{Level: it.Level, Up: it.Up, Why: it.Why}
			if !it.Until.IsZero() {
				n.Trust.Until = &it.Until
			}
		}
		out.Items = append(out.Items, n)
	}
	writeJSON(w, http.StatusOK, out)
	if cursor == "" {
		if err := s.Notifications.MarkSeen(ctx, actor(r), seenAt); err != nil {
			slog.ErrorContext(ctx, "mark notifications seen", "err", err) // the list is already sent
		}
	}
}

// notificationSettings sets the three switches. Invites, access and moderation notices are always on.
func (s *Server) notificationSettings(w http.ResponseWriter, r *http.Request) {
	if s.me(w, r) == nil {
		return
	}
	var in Prefs
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Notifications.UpdateSettings(r.Context(), actor(r), notifications.Prefs{Reactions: in.Reactions, Follows: in.Follows, NewTracks: in.NewTracks}); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}
