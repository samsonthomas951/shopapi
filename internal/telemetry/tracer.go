// Package telemetry sets up the OpenTelemetry SDK for a service.
//
// The Setup function reads OTEL_* environment variables, wires an
// OTLP HTTP exporter pointing at Jaeger (or any OTLP-compatible
// backend), and installs the result as the global TracerProvider.
//
// Service code never imports this package directly — it just uses
// otel.Tracer("name") and trusts the global provider.
package telemetry

import (
	"context"
	"fmt"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.27.0"
)

// Setup installs the global tracer provider. The returned Shutdown
// function flushes pending spans on graceful shutdown — call it from
// main.
//
// If OTEL_EXPORTER_OTLP_ENDPOINT is empty, this falls back to a no-op
// provider so your code can run without Jaeger (e.g. unit tests).
func Setup(ctx context.Context, serviceName string) (shutdown func(context.Context) error, err error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" {
		// No-op: leave the global provider unchanged. Spans go nowhere.
		return func(context.Context) error { return nil }, nil
	}

	// The OTLP HTTP exporter expects just the host[:port], without
	// scheme. Strip http://.
	hostPort := endpoint
	for _, pfx := range []string{"http://", "https://"} {
		if len(hostPort) > len(pfx) && hostPort[:len(pfx)] == pfx {
			hostPort = hostPort[len(pfx):]
			break
		}
	}

	exporter, err := otlptracehttp.New(ctx,
		otlptracehttp.WithEndpoint(hostPort),
		otlptracehttp.WithInsecure(),  // dev only — real prod uses TLS
	)
	if err != nil {
		return nil, fmt.Errorf("otlp exporter: %w", err)
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName(serviceName),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("resource: %w", err)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter,
			sdktrace.WithBatchTimeout(2*time.Second),
		),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		// Real prod: ParentBased(TraceIDRatioBased(0.05)) — keep 5%
		// of traces but always finish a parent's children.
	)

	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return tp.Shutdown, nil
}
