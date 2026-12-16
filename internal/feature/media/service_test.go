package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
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

// jpegWithEXIF inserts an APP1 Exif segment right after the SOI marker.
func jpegWithEXIF() []byte {
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil)
	b := buf.Bytes()
	app1 := append([]byte{0xFF, 0xE1, 0x00, 0x10}, []byte("Exif\x00\x00GPSDATA!")...)
	return append(append(append([]byte{}, b[:2]...), app1...), b[2:]...)
}

func TestUpload(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	store := fakeStore{}
	s := NewService(pool, store, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "O"})

	img, err := s.Upload(ctx, a, bytes.NewReader(pngBytes(30, 20)))
	if err != nil || img.Width != 30 || img.Height != 20 || !strings.HasPrefix(img.URL, "https://cdn/"+a.UserID+"/") {
		t.Fatalf("png: %+v %v", img, err)
	}
	img, err = s.Upload(ctx, a, bytes.NewReader(jpegWithEXIF()))
	if err != nil {
		t.Fatalf("jpeg: %v", err)
	}
	stored := store[strings.TrimPrefix(img.URL, "https://cdn/")]
	if bytes.Contains(stored, []byte("GPSDATA")) {
		t.Fatal("EXIF survived re-encoding")
	}

	var ve *apperr.ValidationError
	for name, data := range map[string][]byte{
		"html":    []byte("<html><script>alert(1)</script>"),
		"too big": append(pngBytes(1, 1), make([]byte, MaxBytes)...),
		"broken":  pngBytes(4, 4)[:30],
	} {
		if _, err := s.Upload(ctx, a, bytes.NewReader(data)); !errors.As(err, &ve) {
			t.Errorf("%s: want validation error, got %v", name, err)
		}
	}
}

func TestAvatar(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	store := fakeStore{}
	s := NewService(pool, store, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := s.Avatar(ctx, a, bytes.NewReader(pngBytes(2, 2))); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("no profile yet: %v", err)
	}
	us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "O"}) // a reader: no posting rights needed

	// 300x100, blue in the middle third, red at the sides: the square crop keeps only blue.
	wide := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for x := range 300 {
		for y := range 100 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 100 && x < 200 {
				c = color.RGBA{0, 0, 255, 255}
			}
			wide.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, wide)
	first, err := s.Avatar(ctx, a, &buf)
	if err != nil || !strings.HasPrefix(first, "avatars/"+a.UserID+"/") || !strings.HasSuffix(first, ".jpg") {
		t.Fatalf("avatar: %q %v", first, err)
	}
	got, err := jpeg.Decode(bytes.NewReader(store[first]))
	if err != nil || got.Bounds().Dx() != 400 || got.Bounds().Dy() != 400 {
		t.Fatalf("stored: %v %v", got.Bounds(), err)
	}
	if r, _, b, _ := got.At(2, 200).RGBA(); r > b {
		t.Errorf("crop not centered: left edge is red")
	}
	if u, _ := us.Get(ctx, a.UserID); u.AvatarPath == nil || *u.AvatarPath != first {
		t.Fatalf("profile not updated: %+v", u)
	}

	second, err := s.Avatar(ctx, a, bytes.NewReader(jpegWithEXIF()))
	if err != nil {
		t.Fatalf("jpeg: %v", err)
	}
	if _, ok := store[first]; ok {
		t.Errorf("old photo not deleted")
	}
	if bytes.Contains(store[second], []byte("GPSDATA")) {
		t.Errorf("kept EXIF")
	}
	var ve *apperr.ValidationError
	for name, data := range map[string][]byte{"gif": []byte("GIF89a not really"), "pdf": []byte("%PDF-1.4 renamed.jpg"), "huge": pngBytes(4097, 10)} {
		if _, err := s.Avatar(ctx, a, bytes.NewReader(data)); !errors.As(err, &ve) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if _, err := s.Avatar(ctx, a, bytes.NewReader(make([]byte, MaxBytes+1))); !errors.As(err, &ve) {
		t.Errorf("6 MB accepted: %v", err)
	}

	if err := s.RemoveAvatar(ctx, a); err != nil {
		t.Fatal(err)
	}
	if u, _ := us.Get(ctx, a.UserID); u.AvatarPath != nil || len(store) != 0 {
		t.Errorf("remove: %+v, store %d files", u.AvatarPath, len(store))
	}

	pool.Exec(ctx, "INSERT INTO avatar_uploads (user_id) SELECT $1 FROM generate_series(1, 8)", a.UserID) // 10 today
	if _, err := s.Avatar(ctx, a, bytes.NewReader(pngBytes(2, 2))); !errors.As(err, &ve) {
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

	img, err := s.Upload(ctx, a, bytes.NewReader(pngBytes(2, 2)))
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimPrefix(img.URL, "https://cdn/")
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
