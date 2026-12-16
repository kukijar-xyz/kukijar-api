// Package cron exposes scheduled jobs as authenticated endpoints, called daily by GitHub Actions.
package cron

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"time"
)

// Prober ends probation for people who now pass its time-based checks.
type Prober interface {
	EndProbations(ctx context.Context) (int, error)
}

// Pruner deletes old notifications.
type Pruner interface {
	Prune(ctx context.Context, olderThan time.Duration) (int64, error)
}

// Job is one more scheduled task; Run returns how many things it handled.
type Job struct {
	Name string
	Run  func(context.Context) (int, error)
}

// Register adds the scheduled-jobs endpoint. users and notes may be nil when there is no database.
func Register(mux *http.ServeMux, secret string, users Prober, notes Pruner, jobs ...Job) {
	mux.HandleFunc("POST /internal/cron/daily", func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-Cron-Secret")
		if secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(secret)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if users != nil {
			n, err := users.EndProbations(r.Context())
			if err != nil {
				slog.Error("cron: end probations", "err", err, "ended", n)
				http.Error(w, "probation sweep failed", http.StatusInternalServerError)
				return
			}
			slog.Info("cron: probations ended", "ended", n)
		}
		if notes != nil {
			n, err := notes.Prune(r.Context(), 90*24*time.Hour)
			if err != nil {
				slog.Error("cron: prune notifications", "err", err)
				http.Error(w, "notification cleanup failed", http.StatusInternalServerError)
				return
			}
			slog.Info("cron: notifications pruned", "deleted", n)
		}
		for _, j := range jobs {
			start := time.Now()
			n, err := j.Run(r.Context())
			if err != nil {
				slog.Error("cron: "+j.Name, "err", err, "done", n)
				http.Error(w, j.Name+" failed", http.StatusInternalServerError)
				return
			}
			slog.Info("cron: "+j.Name, "done", n, "took", time.Since(start))
		}
		slog.Info("cron ran")
		w.WriteHeader(http.StatusNoContent)
	})
}
