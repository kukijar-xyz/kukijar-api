package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the distroless image has no zone files; posting days follow the viewer's zone

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/orkhan-huseyn/kukijar/internal/adapter/api"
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
	"github.com/orkhan-huseyn/kukijar/internal/platform/analytics"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db"
	applog "github.com/orkhan-huseyn/kukijar/internal/platform/log"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
	"github.com/orkhan-huseyn/kukijar/internal/platform/telemetry"
)

func main() {
	applog.Setup()
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	applog.ReportErrors(cfg.PostHogKey, cfg.PostHogHost, cfg.Version)
	analytics.Init(cfg.PostHogKey, cfg.PostHogHost, cfg.SessionSecret)
	stopTelemetry, err := telemetry.Setup(ctx, cfg.Version)
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stopTelemetry(flushCtx); err != nil {
			slog.Warn("telemetry: flush failed", "err", err)
		}
	}()

	requestLog, stopLogs, err := telemetry.RequestLogger(ctx, cfg.Version)
	if err != nil {
		return fmt.Errorf("request logging: %w", err)
	}
	if stopLogs != nil {
		defer func() {
			flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := stopLogs(flush); err != nil {
				slog.Warn("request log flush failed", "err", err)
			}
		}()
	}
	var pool *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		if pool, err = db.Open(ctx, cfg.DatabaseURL); err != nil {
			return err
		}
		defer pool.Close()
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
	}

	deps := api.Deps{RequestLog: requestLog, Cfg: cfg, Pool: pool, Verifier: auth.NewVerifier(cfg.SessionSecret)}
	if pool != nil {
		deps.Users = users.NewService(pool)
		deps.Tracks = tracks.NewService(pool, deps.Users)
		deps.Roadmaps = roadmaps.NewService(pool, markdown.NewStep())
		deps.Trust = trust.NewService(pool)
		store, err := storage.New(cfg.BucketEndpoint, cfg.BucketRegion, cfg.BucketKey, cfg.BucketSecret, cfg.BucketName)
		if err != nil {
			return fmt.Errorf("image storage: %w", err)
		}
		deps.Store = store
		deps.Posts = posts.NewService(pool, deps.Users, markdown.New(storage.PublicPrefix))
		deps.Media = media.NewService(pool, store, deps.Users)
		deps.Clubs = clubs.NewService(pool, deps.Media)
		deps.Follows = follows.NewService(pool)
		deps.Feed = feed.NewService(pool)
		deps.Reactions = reactions.NewService(pool, deps.Users)
		deps.Saves = saves.NewService(pool, deps.Users)
		deps.Discover = discover.NewService(pool)
		deps.Sharecard = sharecard.NewService(pool, store)
		deps.Notifications = notifications.NewService(pool)
		deps.Drafts = drafts.NewService(pool, deps.Users, deps.Posts)
	}
	if cfg.AppleBundleID != "" {
		deps.Apple = auth.NewApple(cfg.AppleBundleID)
	}
	if cfg.SignInEnabled() && deps.Users != nil {
		deps.Auth = auth.NewClient(cfg.GitHubClientID, cfg.GitHubSecret, cfg.GoogleClientID, cfg.GoogleSecret)
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           otelhttp.NewHandler(api.NewRouter(deps), "http.server"),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	slog.Info("listening", "port", cfg.Port, "app_url", cfg.AppURL)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("shut down")
	return nil
}
