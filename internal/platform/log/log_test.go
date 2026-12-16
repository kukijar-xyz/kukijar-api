package log

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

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
