package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/config"
)

func TestBrowserTransport(t *testing.T) {
	s := &Server{Deps{Cfg: config.Config{AppURL: "https://api.test", FrontendURL: "https://web.test"}}}
	called := false
	h := s.cors(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(200) }))
	for _, tc := range []struct {
		origin, method, headers string
		want                    int
	}{
		{"https://web.test", "POST", "authorization, content-type, x-timezone", 204},
		{"https://evil.test", "POST", "authorization", 403},
		{"null", "GET", "", 403},
		{"https://web.test", "TRACE", "", 403},
		{"https://web.test", "POST", "x-cron-secret", 403},
	} {
		r := httptest.NewRequest("OPTIONS", "/api/v1/posts", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Access-Control-Request-Method", tc.method)
		r.Header.Set("Access-Control-Request-Headers", tc.headers)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want || called {
			t.Fatalf("preflight: %d, reached handler %v", w.Code, called)
		}
		if w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatal("API must not authenticate cookies")
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/me", nil)
	r.Header.Set("Origin", "https://web.test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !called || w.Header().Get("Access-Control-Allow-Origin") != "https://web.test" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response headers: %v", w.Header())
	}
}

func TestBackendRoutesWithoutDatabase(t *testing.T) {
	h := NewRouter(Deps{Cfg: config.Config{Version: "test"}})
	for path, status := range map[string]int{"/healthz": 200, "/healthz?db=1": 503, "/": 404, "/login": 404, "/static/js/app.js": 404, "/api/v1/me": 503} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}

func TestAPIUnknownMethodAndJSON(t *testing.T) {
	h := New(Deps{})
	for path, status := range map[string]int{"/api/v1/colors": 405, "/api/v1/no-such-route": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PATCH", path, nil))
		if w.Code != status || w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	for _, body := range []string{`{"name":"x"} {}`, `{"name":"x"} garbage`, `{"unknown":true}`} {
		var v struct {
			Name string `json:"name"`
		}
		if err := decode(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(body)), &v); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
