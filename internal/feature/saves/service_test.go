package saves

import (
	"context"
	"errors"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestSaves(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	s := NewService(pool, users.NewService(pool))
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	pool.Exec(ctx, `INSERT INTO users (id, handle, display_name, color) VALUES ($1, 'aaa', 'A', 'blue')`, a.UserID)
	pool.Exec(ctx, `INSERT INTO tracks (id, owner_id, slug, title) VALUES ('t1', $1, 't', 'T')`, a.UserID)
	pool.Exec(ctx, `INSERT INTO posts (id, author_id, track_id) VALUES ('p1', $1, 't1'), ('p2', $1, 't1')`, a.UserID)

	if err := s.Set(ctx, a, "missing", true); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("saved a missing post: %v", err)
	}
	s.Set(ctx, a, "p1", true)
	s.Set(ctx, a, "p1", true) // twice is fine
	if got, _ := s.Among(ctx, a, []string{"p1", "p2"}); !got["p1"] || got["p2"] {
		t.Fatalf("among: %v", got)
	}
	s.Set(ctx, a, "p1", false)
	if got, _ := s.Among(ctx, a, []string{"p1"}); got["p1"] {
		t.Fatal("unsave didn't stick")
	}
	if got, _ := s.Among(ctx, nil, []string{"p1"}); len(got) != 0 {
		t.Fatal("signed-out reader has saves")
	}
}
