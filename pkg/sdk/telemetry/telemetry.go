// Package telemetry propagates traces and business identifiers.
package telemetry

import (
	"context"

	core "github.com/alex-bogatiuk/metapus/internal/platform/telemetry"
)

func BusinessIDs(ctx context.Context, fallback string) core.BusinessContext {
	return core.BusinessIDs(ctx, fallback)
}

// ConfigureMetrics installs the platform's OpenTelemetry metrics provider from environment settings.
func ConfigureMetrics(ctx context.Context, serviceName, serviceVersion string, getenv func(string) string) (func(context.Context) error, error) {
	return core.ConfigureMetrics(ctx, serviceName, serviceVersion, getenv)
}

func ContinueTrace(ctx context.Context, traceparent string) context.Context {
	return core.ContinueTrace(ctx, traceparent)
}

func Traceparent(ctx context.Context) string { return core.Traceparent(ctx) }

func WithBusinessContext(ctx context.Context, correlationID string, causationID string) context.Context {
	return core.WithBusinessContext(ctx, correlationID, causationID)
}
