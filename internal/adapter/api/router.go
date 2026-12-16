package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/orkhan-huseyn/kukijar/internal/adapter/cron"
	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	applog "github.com/orkhan-huseyn/kukijar/internal/platform/log"
)

// NewRouter wires the API and the non-HTML endpoints used by clients and operations.
func NewRouter(d Deps) http.Handler {
	s := &Server{d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /auth/{provider}", s.oauthStart)
	mux.HandleFunc("GET /auth/{provider}/callback", s.oauthCallback)
	var prober cron.Prober
	var pruner cron.Pruner
	var jobs []cron.Job
	if d.Users != nil {
		prober, pruner = d.Users, d.Notifications
		jobs = []cron.Job{
			{Name: "clean up drafts", Run: func(ctx context.Context) (int, error) { n, err := d.Drafts.Cleanup(ctx); return int(n), err }},
			{Name: "prune unused pictures", Run: d.Media.PruneImages},
			{Name: "update trust", Run: d.Trust.RunWeek},
			{Name: "open chapters", Run: d.Clubs.OpenToday},
		}
		mux.Handle("/api/", New(d))
		mux.Handle("GET /media/{path...}", s.authenticate(http.HandlerFunc(s.mediaFile)))
		mux.HandleFunc("GET /og/p/{file}", s.shareCard)
		mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	} else {
		mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, 503, "unavailable", "Database is not configured.", "")
		})
	}
	cron.Register(mux, d.Cfg.CronSecret, prober, pruner, jobs...)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, 404, "not_found", "No such endpoint.", "")
	})
	return s.cors(analytics.Visitors(applog.Requests(withZone(mux), Panic, d.RequestLog)))
}

func withZone(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(posts.WithZone(r.Context(), posts.ZoneOf(r.Header.Get("X-Timezone")))))
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		origin := r.Header.Get("Origin")
		if origin != "" && origin == s.Cfg.PublicURL() {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Expose-Headers", "X-App-Version, Allow")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			if origin == "" || origin != s.Cfg.PublicURL() {
				writeErr(w, 403, "forbidden", "This origin is not allowed.", "")
				return
			}
			switch r.Header.Get("Access-Control-Request-Method") {
			case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE":
			default:
				writeErr(w, 403, "forbidden", "This method is not allowed.", "")
				return
			}
			for _, header := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
				switch strings.ToLower(strings.TrimSpace(header)) {
				case "", "authorization", "content-type", "x-timezone":
				default:
					writeErr(w, 403, "forbidden", "This header is not allowed.", "")
					return
				}
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Timezone")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// healthz keeps the deployment probe and optional database readiness check unchanged.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-App-Version", s.Cfg.Version)
	if r.URL.Query().Get("db") == "1" {
		if s.Pool == nil {
			http.Error(w, "no database", 503)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.Pool.Ping(ctx); err != nil {
			http.Error(w, "db error", 503)
			return
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok"))
}
