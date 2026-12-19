package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

type fakeStore map[string][]byte

func (f fakeStore) Put(_ context.Context, path, _ string, body io.Reader) (string, error) {
	f[path], _ = io.ReadAll(body)
	return "https://cdn/" + path, nil
}

func (f fakeStore) Delete(_ context.Context, path string) error {
	delete(f, path)
	return nil
}

func pngBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestAddImage(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, fakeStore{}, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := s.AddImage(ctx, a, a.UserID+"/x.png", 1, 1); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("no profile yet: %v", err)
	}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "O"})

	img, err := s.AddImage(ctx, a, a.UserID+"/01J.webp", 30, 20)
	if err != nil || img.ID == "" || img.URL != "/media/"+a.UserID+"/01J.webp" || img.Width != 30 || img.Height != 20 {
		t.Fatalf("add: %+v %v", img, err)
	}
	for _, path := range []string{"00000000-0000-0000-0000-000000000002/x.png", "uploads/" + a.UserID + "/x.png",
		a.UserID + "/../00000000-0000-0000-0000-000000000002/x.png", a.UserID + "/", "", "avatars/" + a.UserID + "/x.jpg"} {
		if _, err := s.AddImage(ctx, a, path, 30, 20); apperr.Fields(err)["path"] == "" {
			t.Errorf("%q accepted: %v", path, err)
		}
	}
	for _, wh := range [][2]int{{0, 20}, {30, -1}, {10_000, 10_000}} {
		if _, err := s.AddImage(ctx, a, a.UserID+"/y.png", wh[0], wh[1]); apperr.Fields(err)["width"] == "" {
			t.Errorf("size %v accepted: %v", wh, err)
		}
	}
}

func TestSetAvatar(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	store := fakeStore{}
	s := NewService(pool, store, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	mine := "avatars/" + a.UserID + "/"
	if err := s.SetAvatar(ctx, a, mine+"1.jpg"); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("no profile yet: %v", err)
	}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "O"}) // a reader: no posting rights needed

	store[mine+"1.jpg"], store[mine+"2.jpg"] = []byte("1"), []byte("2")
	if err := s.SetAvatar(ctx, a, mine+"1.jpg"); err != nil {
		t.Fatal(err)
	}
	if u, _ := us.Get(ctx, a.UserID); u.AvatarPath == nil || *u.AvatarPath != mine+"1.jpg" {
		t.Fatalf("profile not updated: %+v", u)
	}
	if err := s.SetAvatar(ctx, a, mine+"2.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store[mine+"1.jpg"]; ok {
		t.Errorf("old photo not deleted")
	}
	for _, path := range []string{"avatars/00000000-0000-0000-0000-000000000002/x.jpg", "uploads/" + a.UserID + "/x.jpg",
		mine + "../00000000-0000-0000-0000-000000000002/x.jpg", a.UserID + "/x.jpg"} {
		if err := s.SetAvatar(ctx, a, path); apperr.Fields(err)["path"] == "" {
			t.Errorf("%q accepted: %v", path, err)
		}
	}
	if u, _ := us.Get(ctx, a.UserID); *u.AvatarPath != mine+"2.jpg" {
		t.Fatalf("a refused path changed the profile: %v", *u.AvatarPath)
	}

	if err := s.RemoveAvatar(ctx, a); err != nil {
		t.Fatal(err)
	}
	if u, _ := us.Get(ctx, a.UserID); u.AvatarPath != nil || len(store) != 0 {
		t.Errorf("remove: %+v, store %d files", u.AvatarPath, len(store))
	}

	pool.Exec(ctx, "INSERT INTO avatar_uploads (user_id) SELECT $1 FROM generate_series(1, 8)", a.UserID) // 10 today
	if err := s.SetAvatar(ctx, a, mine+"3.jpg"); apperr.Fields(err)["photo"] == "" {
		t.Errorf("11th photo today accepted: %v", err)
	}
}

func TestPrivateAndPrune(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	store := fakeStore{}
	s := NewService(pool, store, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "aaa", DisplayName: "A"})

	path := a.UserID + "/draft.png"
	store[path] = []byte("png")
	img, err := s.AddImage(ctx, a, path, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if private, ok, _ := s.Private(ctx, path, a.UserID); !private || !ok {
		t.Fatalf("author can't see their unposted picture")
	}
	if _, ok, _ := s.Private(ctx, path, "00000000-0000-0000-0000-000000000002"); ok {
		t.Fatalf("someone else sees an unposted picture")
	}
	if private, ok, _ := s.Private(ctx, "avatars/x.png", ""); private || !ok {
		t.Fatalf("files that aren't post pictures stay public")
	}

	// A week old and in a live draft: kept. In no draft: deleted, file first.
	pool.Exec(ctx, "UPDATE post_images SET created_at = now() - interval '8 days'")
	pool.Exec(ctx, `INSERT INTO drafts (id, author_id, content) VALUES ('D1', $1, $2)`, a.UserID,
		`{"v":1,"chunks":[{"id":"c1","blocks":[{"id":"a1","type":"picture","image_id":"`+img.ID+`"}]}]}`)
	if n, err := s.PruneImages(ctx); err != nil || n != 0 {
		t.Fatalf("pruned a picture a draft uses: %d %v", n, err)
	}
	pool.Exec(ctx, "DELETE FROM drafts")
	if n, err := s.PruneImages(ctx); err != nil || n != 1 || len(store) != 0 {
		t.Fatalf("prune: %d %v, %d files left", n, err, len(store))
	}
}
