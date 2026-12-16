// Package api serves the REST API. Only Bearer tokens authenticate API requests; cookies are ignored.
// The contract is api/openapi.yaml.
package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/orkhan-huseyn/kukijar/internal/feature/clubs"
	"github.com/orkhan-huseyn/kukijar/internal/feature/discover"
	"github.com/orkhan-huseyn/kukijar/internal/feature/drafts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/feed"
	"github.com/orkhan-huseyn/kukijar/internal/feature/follows"
	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/notifications"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/feature/reactions"
	"github.com/orkhan-huseyn/kukijar/internal/feature/roadmaps"
	"github.com/orkhan-huseyn/kukijar/internal/feature/saves"
	"github.com/orkhan-huseyn/kukijar/internal/feature/sharecard"
	"github.com/orkhan-huseyn/kukijar/internal/feature/tracks"
	"github.com/orkhan-huseyn/kukijar/internal/feature/trust"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	applog "github.com/orkhan-huseyn/kukijar/internal/platform/log"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

// Deps are wired in main; services are absent only when no database is configured.
type Deps struct {
	RequestLog    *slog.Logger
	Pool          *pgxpool.Pool
	Auth          *auth.Client
	Store         *storage.Client
	Sharecard     *sharecard.Service
	Trust         *trust.Service
	Cfg           config.Config
	Verifier      *auth.Verifier
	Apple         *auth.Apple // nil turns Sign in with Apple off
	Users         *users.Service
	Tracks        *tracks.Service
	Posts         *posts.Service
	Media         *media.Service
	Follows       *follows.Service
	Feed          *feed.Service
	Reactions     *reactions.Service
	Saves         *saves.Service
	Discover      *discover.Service
	Notifications *notifications.Service
	Drafts        *drafts.Service
	Roadmaps      *roadmaps.Service
	Clubs         *clubs.Service
}

type Server struct{ Deps }

const maxJSON = 1 << 20 // the largest JSON body is a ten-chunk kuki

func New(d Deps) http.Handler {
	s := &Server{d}
	mux := http.NewServeMux()
	s.authRoutes(mux)
	s.meRoutes(mux)
	s.feedRoutes(mux)
	s.postRoutes(mux)
	s.trackRoutes(mux)
	s.notificationRoutes(mux)
	s.inviteRoutes(mux)
	s.discoverRoutes(mux)
	s.draftRoutes(mux)
	s.roadmapRoutes(mux)
	s.clubRoutes(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"} {
			probe := r.Clone(r.Context())
			probe.Method = method
			_, pattern := mux.Handler(probe)
			if pattern != "" && pattern != "/api/" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeErr(w, 405, "method_not_allowed", "This endpoint does not accept that method.", "")
			return
		}
		writeErr(w, http.StatusNotFound, "not_found", "No such endpoint.", "")
	})
	return s.authenticate(mux)
}

type userKey struct{}

// authenticate reads the Bearer token and, when the person has finished onboarding, their profile.
// No header means a signed-out request; a bad token is a 401 so the app knows to sign in again.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if h == "" {
			next.ServeHTTP(w, r)
			return
		}
		tok, ok := strings.CutPrefix(h, "Bearer ")
		a, err := s.Verifier.Verify(tok)
		if !ok || err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in again.", "")
			return
		}
		applog.SetUser(r.Context(), a.UserID)
		ctx := auth.WithActor(r.Context(), a)
		u, err := s.Users.Get(ctx, a.UserID)
		switch {
		case err == nil:
			ctx = context.WithValue(ctx, userKey{}, u)
		case !errors.Is(err, apperr.ErrNotFound): // not found: signed in, not onboarded yet
			s.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userFrom(ctx context.Context) *users.User {
	u, _ := ctx.Value(userKey{}).(*users.User)
	return u
}

// me returns the signed-in person, or answers 401 (no token) or 403 onboarding_required and returns nil.
func (s *Server) me(w http.ResponseWriter, r *http.Request) *users.User {
	if u := userFrom(r.Context()); u != nil {
		return u
	}
	if auth.ActorFrom(r.Context()) == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
	} else {
		writeErr(w, http.StatusForbidden, "onboarding_required", "Pick a handle first.", "")
	}
	return nil
}

func actor(r *http.Request) *auth.Actor { return auth.ActorFrom(r.Context()) }

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field,omitempty"`
	} `json:"error"`
}

func writeErr(w http.ResponseWriter, status int, code, msg, field string) {
	var b errBody
	b.Error.Code, b.Error.Message, b.Error.Field = code, msg, field
	writeJSON(w, status, b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// fail maps a service error to a JSON error: one place for every handler.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve *apperr.ValidationError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &ve):
		writeErr(w, http.StatusUnprocessableEntity, "invalid", ve.Msg, ve.Field)
	case errors.Is(err, apperr.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "We couldn't find that.", "")
	case errors.Is(err, apperr.ErrForbidden):
		if actor(r) == nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "Sign in first.", "")
			return
		}
		writeErr(w, http.StatusForbidden, "forbidden", cmp.Or(apperr.Reason(err), "You can't do that."), "")
	case errors.Is(err, apperr.ErrConflict):
		writeErr(w, http.StatusConflict, "conflict", "This changed somewhere else. Load it again.", "")
	case errors.Is(err, apperr.ErrGone):
		writeErr(w, http.StatusGone, "gone", "This was deleted.", "")
	case errors.Is(err, apperr.ErrRateLimited):
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "You've used today's posts. Come back tomorrow.", "")
	case errors.As(err, &tooBig):
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "That's too big.", "")
	case errors.Is(r.Context().Err(), context.Canceled):
		w.WriteHeader(499) // the app went away; not our error
	default:
		slog.ErrorContext(r.Context(), "api request failed", "err", err, "method", r.Method, "path", r.URL.Path)
		writeErr(w, http.StatusInternalServerError, "server_error", "Something went wrong on our side.", "")
	}
}

// decode reads a JSON body into v, refusing unknown fields so typos in the app show up early.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSON))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return apperr.Invalid("body", "Send a JSON body: "+err.Error())
	}
	var extra any
	if err := d.Decode(&extra); !errors.Is(err, io.EOF) {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return apperr.Invalid("body", "Send exactly one JSON value.")
	}
	return nil
}

// Panic answers a panic with a JSON 500; the request logger has already logged it.
func Panic(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusInternalServerError, "server_error", "Something went wrong on our side.", "")
}
