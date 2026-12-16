package log

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// Setup logs JSON to stdout with the code location of each line, plus request_id and user_id for lines
// logged with a request's context (slog.InfoContext and friends).
func Setup() *slog.Logger {
	l := slog.New(requestHandler{slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{AddSource: true})})
	slog.SetDefault(l)
	return l
}

type requestInfo struct{ id, userID string }

type requestKey struct{}

// SetUser records the signed-in user for the request's log lines; auth middleware calls it.
func SetUser(ctx context.Context, userID string) {
	if ri, ok := ctx.Value(requestKey{}).(*requestInfo); ok {
		ri.userID = userID
	}
}

// RequestID is the ID on this request's log lines and error events, or "" outside a request.
func RequestID(ctx context.Context) string {
	if ri, ok := ctx.Value(requestKey{}).(*requestInfo); ok {
		return ri.id
	}
	return ""
}

func requestAttrs(ctx context.Context) []slog.Attr {
	var as []slog.Attr
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		as = append(as, slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	ri, ok := ctx.Value(requestKey{}).(*requestInfo)
	if !ok {
		return as
	}
	as = append(as, slog.String("request_id", ri.id))
	if ri.userID != "" {
		as = append(as, slog.String("user_id", ri.userID))
	}
	return as
}

type requestHandler struct{ slog.Handler }

func (h requestHandler) Handle(ctx context.Context, r slog.Record) error {
	r.AddAttrs(requestAttrs(ctx)...)
	return h.Handler.Handle(ctx, r)
}

func (h requestHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return requestHandler{h.Handler.WithAttrs(as)}
}

func (h requestHandler) WithGroup(name string) slog.Handler {
	return requestHandler{h.Handler.WithGroup(name)}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Requests gives each request an ID (also sent back as X-Request-ID), logs one line per request,
// and turns panics into the given 500 handler.
func Requests(next http.Handler, onPanic http.HandlerFunc, requestLog *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := make([]byte, 8)
		rand.Read(id)
		r = r.WithContext(context.WithValue(r.Context(), requestKey{}, &requestInfo{id: hex.EncodeToString(id)}))
		w.Header().Set("X-Request-ID", RequestID(r.Context()))
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				slog.ErrorContext(r.Context(), "panic", "err", p, "method", r.Method, "path", r.URL.Path,
					"user_agent", r.UserAgent(), "referer", r.Referer(), "stack", string(debug.Stack()))
				sw.status = http.StatusInternalServerError
				onPanic(sw, r)
			}
			level := slog.LevelInfo
			if sw.status >= 500 {
				level = slog.LevelWarn // warn, not error: the cause is logged as an error already
			}
			elapsed := time.Since(start).Milliseconds()
			if requestLog != nil {
				// Paths, user IDs, headers and free-form log messages stay out of the OTLP request summary.
				method := r.Method
				switch method {
				case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
				default:
					method = "OTHER"
				}
				requestLog.Log(r.Context(), level, "request", "request_id", RequestID(r.Context()), "method", method, "status", sw.status, "duration_ms", elapsed)
			}
			slog.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path, "status", sw.status,
				"duration_ms", elapsed)
		}()
		next.ServeHTTP(sw, r)
	})
}

// ReportErrors also sends every error-level log line to PostHog error tracking. An empty key does nothing.
func ReportErrors(key, host, version string) {
	if key == "" {
		return
	}
	slog.SetDefault(slog.New(&posthogHandler{Handler: slog.Default().Handler(), key: key,
		url: host + "/i/v0/e/", version: version, client: &http.Client{Timeout: 5 * time.Second}}))
}

type posthogHandler struct {
	slog.Handler
	key, url, version string
	client            *http.Client
	attrs             []slog.Attr
}

func (h *posthogHandler) WithAttrs(as []slog.Attr) slog.Handler {
	c := *h
	c.Handler = h.Handler.WithAttrs(as)
	c.attrs = append(append([]slog.Attr{}, h.attrs...), as...)
	return &c
}

// shortcut: groups are not flattened into the PostHog properties; nothing here uses slog groups yet.
func (h *posthogHandler) WithGroup(name string) slog.Handler {
	c := *h
	c.Handler = h.Handler.WithGroup(name)
	return &c
}

func (h *posthogHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		props := map[string]any{"$process_person_profile": false, "release": h.version}
		value := r.Message
		add := func(a slog.Attr) bool {
			switch a.Key {
			case "user_id": // events stay anonymous
			case "err":
				value = a.Value.String()
			default:
				props[a.Key] = a.Value.String()
			}
			return true
		}
		for _, a := range append(requestAttrs(ctx), h.attrs...) {
			add(a)
		}
		r.Attrs(add)
		props["$exception_list"] = []map[string]any{{"type": r.Message, "value": value,
			"mechanism":  map[string]any{"handled": r.Message != "panic", "synthetic": false},
			"stacktrace": map[string]any{"type": "raw", "frames": stackFrames()}}}
		body, _ := json.Marshal(map[string]any{"api_key": h.key, "event": "$exception",
			"distinct_id": "kukijar-server", "timestamp": r.Time, "properties": props})
		go h.send(body)
	}
	return h.Handler.Handle(ctx, r)
}

// stackFrames is the caller's stack in PostHog's raw format, oldest call first, without slog and this handler.
func stackFrames() []map[string]any {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	var out []map[string]any
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, "log/slog.") && !strings.HasPrefix(f.Function, "runtime.") &&
			!strings.Contains(f.Function, "/platform/log.(*posthogHandler)") && !strings.HasSuffix(f.Function, "/platform/log.stackFrames") {
			out = append(out, map[string]any{"platform": "custom", "lang": "go", "resolved": true,
				"function": f.Function, "filename": f.File, "lineno": f.Line,
				"in_app": strings.Contains(f.Function, "/kukijar/")})
		}
		if !more {
			break
		}
	}
	slices.Reverse(out) // PostHog lists frames oldest call first
	return out
}

func (h *posthogHandler) send(body []byte) {
	resp, err := h.client.Post(h.url, "application/json", bytes.NewReader(body))
	if err != nil {
		slog.Warn("posthog: send failed", "err", err) // warn, not error: an error would loop back here
		return
	}
	resp.Body.Close()
}
