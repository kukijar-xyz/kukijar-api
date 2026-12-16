// Package telemetry sends OpenTelemetry metrics (HTTP server and Go runtime) and traces over OTLP (PostHog in
// production). Where and how is set by the standard OTEL_* environment variables, read by the SDK itself.
package telemetry

import (
