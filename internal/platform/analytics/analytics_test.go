package analytics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCapture(t *testing.T) {
	got := make(chan map[string]any, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e map[string]any
		_ = json.NewDecoder(r.Body).Decode(&e)
		got <- e
	}))
	defer srv.Close()
	defer Init("", "", "")

	Capture("u1", "ignored", nil) // off until Init
	Init("key", srv.URL, "salt")
	Capture("", "kuki_opened", Props{"kuki_id": "p1"})
	select {
	case e := <-got:
		props := e["properties"].(map[string]any)
		if e["event"] != "kuki_opened" || e["distinct_id"] != "anonymous" || props["$process_person_profile"] != false || props["kuki_id"] != "p1" {
			t.Fatalf("event = %v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event sent")
	}
	if len(got) != 0 {
		t.Fatal("sent an event before Init")
	}
}

func TestVisitors(t *testing.T) {
	Init("key", "", "salt")
	defer Init("", "", "")
	id := func(ip, ua string) (got string) {
		r := httptest.NewRequest("GET", "/p/x", nil)
		r.Header.Set("X-Forwarded-For", ip+", 10.0.0.1")
		r.Header.Set("User-Agent", ua)
		Visitors(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = Viewer(r.Context(), nil) })).
			ServeHTTP(httptest.NewRecorder(), r)
		return got
	}
	a := id("1.2.3.4", "Safari")
	if a == "" || a != id("1.2.3.4", "Safari") || a == id("5.6.7.8", "Safari") || a == id("1.2.3.4", "Firefox") {
		t.Fatalf("visitor IDs: same reader must match, others differ (got %q)", a)
	}
}
