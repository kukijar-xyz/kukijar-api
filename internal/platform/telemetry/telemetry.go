// Package telemetry sends OpenTelemetry metrics (HTTP server and Go runtime) and traces over OTLP (PostHog in
// production). Where and how is set by the standard OTEL_* environment variables, read by the SDK itself.
package telemetry

import (
	"context"
	"errors"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// RequestLogger exports only the fixed request summary when a dedicated logs URL is configured.
func RequestLogger(ctx context.Context, version string) (*slog.Logger, func(context.Context) error, error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") == "" {
		return nil, nil, nil
	}
	res, err := serviceResource(ctx, version)
	if err != nil {
		return nil, nil, err
	}
	exp, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, nil, err
	}
	provider := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)))
	return otelslog.NewLogger("kukijar", otelslog.WithLoggerProvider(provider)), provider.Shutdown, nil
}

func serviceResource(ctx context.Context, version string) (*resource.Resource, error) {
	return resource.New(ctx,
		resource.WithAttributes(attribute.String("service.name", "kukijar"), attribute.String("service.version", version)),
		resource.WithFromEnv())
}

// Setup installs the global meter and tracer providers (metrics every minute, spans in batches) and starts runtime
// metrics. Without OTEL_EXPORTER_OTLP_ENDPOINT it does nothing: the global providers stay no-ops. Call the returned
// func on exit to flush the last batches.
func Setup(ctx context.Context, version string) (shutdown func(context.Context) error, err error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil
	}
	res, err := serviceResource(ctx, version)
	if err != nil {
		return nil, err
	}
	mexp, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}
	texp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(mexp, sdkmetric.WithInterval(time.Minute))),
		sdkmetric.WithResource(res))
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(texp), sdktrace.WithResource(res))
	otel.SetMeterProvider(mp)
	otel.SetTracerProvider(tp)
	if err := runtime.Start(); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error { return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx)) }, nil
}
