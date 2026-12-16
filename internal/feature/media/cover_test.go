package media

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestCover(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	store := fakeStore{}
	s := NewService(pool, store, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "O"})

	// A large PNG is scaled to coverWidth and stored as JPEG.
	path, err := s.Cover(ctx, a, bytes.NewReader(pngBytes(800, 1200)))
	if err != nil || !strings.HasPrefix(path, "covers/") || !strings.HasSuffix(path, ".jpg") {
		t.Fatalf("cover: %q %v", path, err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(store[path]))
	if err != nil || cfg.Width != coverWidth || cfg.Height != 600 {
		t.Fatalf("stored cover: %+v %v", cfg, err)
	}
	// A small one keeps its size.
	if path, err = s.Cover(ctx, a, bytes.NewReader(pngBytes(100, 150))); err != nil {
		t.Fatal(err)
	}
	if cfg, _ = jpeg.DecodeConfig(bytes.NewReader(store[path])); cfg.Width != 100 {
		t.Fatalf("small cover: %+v", cfg)
	}

	if _, err := s.Cover(ctx, a, bytes.NewReader(make([]byte, MaxBytes+1))); apperr.Fields(err)["cover"] == "" {
		t.Fatalf("too large: %v", err)
	}
	if _, err := s.Cover(ctx, a, strings.NewReader("not a picture")); apperr.Fields(err)["cover"] == "" {
		t.Fatalf("not a picture: %v", err)
	}
	if _, err := s.Cover(ctx, nil, bytes.NewReader(pngBytes(10, 10))); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("signed out: %v", err)
	}
}
