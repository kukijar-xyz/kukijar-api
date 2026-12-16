package db

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/orkhan-huseyn/kukijar/migrations"
)

// Migrate applies pending goose migrations; run on startup so deploys and compose need no extra step.
// It logs each one applied and the resulting version, so deploy logs show what ran.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		return err
	}
	results, err := p.Up(ctx)
	for _, r := range results {
		if r.Error == nil {
			slog.Info("migration applied", "file", r.Source.Path, "took", r.Duration)
		}
	}
	if err != nil {
		return err // goose's error names the failing file
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	slog.Info("database migrated", "version", v, "applied", len(results))
	return nil
}
