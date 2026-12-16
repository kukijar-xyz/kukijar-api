package telemetry

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	applog "github.com/orkhan-huseyn/kukijar/internal/platform/log"
	"go.opentelemetry.io/otel"
	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestRequestLogExport(t *testing.T) {
	ctx := context.Background()
	logBatch := new(logs.ExportLogsServiceRequest)
	traceBatch := new(traces.ExportTraceServiceRequest)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/v1/logs":
			if bytes.Contains(body, []byte("private-value")) {
				t.Error("private data in exported record")
			}
			err = proto.Unmarshal(body, logBatch)
		case "/v1/traces":
			err = proto.Unmarshal(body, traceBatch)
		}
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer receiver.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", receiver.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")
	if l, _, err := RequestLogger(ctx, "test"); err != nil || l != nil {
		t.Fatal("generic endpoint enabled logs")
	}
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", receiver.URL+"/v1/logs")
	stop, err := Setup(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	logger, flush, err := RequestLogger(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	spanCtx, span := otel.Tracer("test").Start(ctx, "http.server")
	rec := httptest.NewRecorder()
	h := applog.Requests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applog.SetUser(r.Context(), "private-value")
		w.WriteHeader(201)
	}), nil, logger)
	h.ServeHTTP(rec, httptest.NewRequestWithContext(spanCtx, "POST", "/private-value", nil))
	span.End()
	if err := flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := stop(ctx); err != nil {
		t.Fatal(err)
	}
	if len(logBatch.ResourceLogs) != 1 || len(traceBatch.ResourceSpans) != 1 {
		t.Fatal("missing exported logs or traces")
	}
	records := logBatch.ResourceLogs[0].ScopeLogs[0].LogRecords
	sent := traceBatch.ResourceSpans[0].ScopeSpans[0].Spans[0]
	if len(records) != 1 || !bytes.Equal(records[0].TraceId, sent.TraceId) || !bytes.Equal(records[0].SpanId, sent.SpanId) {
		t.Fatal("log and span IDs differ")
	}
	for _, a := range records[0].Attributes {
		if a.Key == "request_id" && a.Value.GetStringValue() == rec.Header().Get("X-Request-ID") {
			return
		}
	}
	t.Fatal("missing request correlation")
}
