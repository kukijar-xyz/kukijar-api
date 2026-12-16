package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/media"
	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
	"github.com/orkhan-huseyn/kukijar/internal/platform/storage"
)

func TestDraftMediaUsesBearerAndPrivateCache(t *testing.T) {
	c, v, pool := newAPI(t)
	owner := c.person(v, 1, "owner")
	other := c.person(v, 2, "other")
	a, _ := v.Verify(owner)
	_, err := pool.Exec(context.Background(), `INSERT INTO post_images (id,owner_id,storage_path,width,height) VALUES ('01J00000000000000000000000',$1,'draft.png',1,1)`, a.UserID)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads++
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "3")
		w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
		w.Header().Set("ETag", `"image"`)
		if r.Method == "GET" {
			w.Write([]byte("png"))
		}
	}))
	defer bucket.Close()
	store, err := storage.New(bucket.URL, "auto", "k", "s", "media")
	if err != nil {
		t.Fatal(err)
	}
	us := users.NewService(pool)
	h := NewRouter(Deps{Cfg: config.Config{AppURL: "https://api.test"}, Verifier: v, Users: us, Store: store, Media: media.NewService(pool, store, us)})
	for _, tc := range []struct {
		token, cookie string
		status        int
	}{
		{"", "", 404}, {other, "", 404}, {"", owner, 404}, {"invalid", "", 401}, {owner, "", 200},
	} {
		before := reads
		r := httptest.NewRequest("GET", "/media/draft.png", nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		if tc.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "kk_at", Value: tc.cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("media: %d %s", w.Code, w.Body)
		}
		if tc.status != 200 && reads != before {
			t.Fatal("unauthorized request reached storage")
		}
		if tc.status == 200 && (w.Body.String() != "png" || w.Header().Get("Cache-Control") != "private, no-cache") {
			t.Fatalf("private response: %s %v", w.Body, w.Header())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/media/avatar.png", nil))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("public image: %d %v", w.Code, w.Header())
	}
}
