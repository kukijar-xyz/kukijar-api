package log

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

func TestReportErrorsSendsOnlyErrorsWithoutUserID(t *testing.T) {
	got := make(chan map[string]any, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev map[string]any
		json.NewDecoder(r.Body).Decode(&ev)
		got <- ev
	}))
	defer srv.Close()

	l := slog.New(&posthogHandler{Handler: slog.NewTextHandler(io.Discard, nil), key: "phc_test",
		url: srv.URL, version: "abc", client: srv.Client()})
	l.Info("request", "path", "/")
	l.With("user_id", "u1").Error("request failed", "err", errors.New("db down"), "path", "/t/x")

	select {
	case ev := <-got:
		props := ev["properties"].(map[string]any)
		exc := props["$exception_list"].([]any)[0].(map[string]any)
		if ev["event"] != "$exception" || ev["api_key"] != "phc_test" || exc["type"] != "request failed" ||
			exc["value"] != "db down" || props["path"] != "/t/x" || props["release"] != "abc" {
			t.Fatalf("unexpected event: %v", ev)
		}
		frames := exc["stacktrace"].(map[string]any)["frames"].([]any)
		last := frames[len(frames)-1].(map[string]any)
		if !strings.HasSuffix(last["function"].(string), "TestReportErrorsSendsOnlyErrorsWithoutUserID") || last["in_app"] != true {
			t.Fatalf("last frame should be the caller: %v", last)
		}
		if _, ok := props["user_id"]; ok {
			t.Fatal("user_id must not be sent")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event sent")
	}
	select {
	case ev := <-got:
		t.Fatalf("info line was sent: %v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRequestLinesCarryRequestAndUserID(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(requestHandler{slog.NewJSONHandler(&buf, nil)}))
	defer slog.SetDefault(prev)

	h := Requests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetUser(r.Context(), "u1") // as auth middleware does, on a derived context
		slog.ErrorContext(r.Context(), "boom")
	}), nil, nil)
	rec := httptest.NewRecorder()
	sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}})
	req := httptest.NewRequest("GET", "/x", nil)
	h.ServeHTTP(rec, req.WithContext(trace.ContextWithSpanContext(req.Context(), sc)))

	id := rec.Header().Get("X-Request-ID")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if id == "" || len(lines) != 2 {
		t.Fatalf("id %q, lines %q", id, lines)
	}
	for _, l := range lines {
		var m map[string]any
		json.Unmarshal([]byte(l), &m)
		if m["trace_id"] != sc.TraceID().String() || m["span_id"] != sc.SpanID().String() {
			t.Fatalf("missing span correlation: %s", l)
		}
		if m["request_id"] != id || m["user_id"] != "u1" {
			t.Fatalf("line missing request_id or user_id: %s", l)
		}
	}
}
