package gateway

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var (
	httpRequests metric.Int64Counter
	httpDuration metric.Float64Histogram
)

// InitMetrics builds the gateway's instruments. Idempotent — safe to
// call multiple times. Panics on instrument-creation error since this
// only fails if the OTel SDK itself is misconfigured.
func InitMetrics() {
	m := otel.Meter("gateway")
	var err error
	httpRequests, err = m.Int64Counter("http_requests_total",
		metric.WithDescription("Count of HTTP requests handled by the gateway"))
	if err != nil {
		panic(err)
	}
	httpDuration, err = m.Float64Histogram("http_request_duration_seconds",
		metric.WithDescription("Wall-clock duration of HTTP requests"))
	if err != nil {
		panic(err)
	}
}

// MetricsMiddleware records the request counter + duration histogram for
// every handled request, tagged by chi's matched route pattern (so
// `/orders/{id}` is one timeseries, not one per id).
func MetricsMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			start := time.Now()
			next.ServeHTTP(ww, r)

			route := chi.RouteContext(r.Context()).RoutePattern()
			if route == "" {
				route = "unmatched"
			}
			attrs := metric.WithAttributes(
				attribute.String("route", route),
				attribute.String("method", r.Method),
				attribute.String("status", strconv.Itoa(ww.Status())),
			)
			httpRequests.Add(r.Context(), 1, attrs)
			httpDuration.Record(r.Context(), time.Since(start).Seconds(), attrs)
		})
	}
}
