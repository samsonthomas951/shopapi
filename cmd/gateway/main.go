package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/samsonthomas951/shopapi/internal/gateway"
	"github.com/samsonthomas951/shopapi/internal/telemetry"
	"github.com/samsonthomas951/shopapi/internal/tlsutil"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	port := envOr("PORT", "8080")
	ordersTarget := mustEnv("ORDERS_GRPC")
	jwtSecret := mustEnv("JWT_SECRET")
	userJWTSecret := mustEnv("USER_JWT_SECRET")
	serviceName := mustEnv("SERVICE_NAME")
	tlsCert := mustEnv("TLS_CERT")
	tlsKey := mustEnv("TLS_KEY")
	tlsCA := mustEnv("TLS_CA")
	ordersServerName := envOr("ORDERS_SERVER_NAME", "orders")

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	otelShutdown, err := telemetry.Setup(ctx, serviceName)
	if err != nil {
		slog.Error("telemetry setup", "err", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelShutdown(shutdownCtx)
	}()
	metricsShutdown, err := telemetry.SetupMetrics(ctx, serviceName)
	if err != nil {
		slog.Error("metrics setup", "err", err)
		os.Exit(1)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = metricsShutdown(shutdownCtx)
	}()
	gateway.InitMetrics()
	slog.Info("telemetry ready")

	creds, err := tlsutil.ClientCreds(tlsCert, tlsKey, tlsCA, ordersServerName)
	if err != nil {
		slog.Error("tls client creds", "err", err)
		os.Exit(1)
	}

	clients, err := gateway.NewClients(ordersTarget, creds, jwtSecret, serviceName)
	if err != nil {
		slog.Error("init clients", "err", err)
		os.Exit(1)
	}
	defer clients.Close()

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(gateway.MetricsMiddleware())

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	gateway.MountRoutes(r, clients, []byte(userJWTSecret))

	// Wrap the chi router with otelhttp. Every incoming request gets
	// a server span named after its route pattern (e.g. "/api/v1/orders").
	handler := otelhttp.NewHandler(r, "gateway",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			// Use chi's matched route pattern when available — gives
			// "/api/v1/orders/{id}" instead of "/api/v1/orders/42".
			if pat := chi.RouteContext(r.Context()).RoutePattern(); pat != "" {
				return r.Method + " " + pat
			}
			return r.Method + " " + r.URL.Path
		}),
	)

	addr := ":" + port
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	var wg sync.WaitGroup
	serverErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		slog.Info("gateway listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			serverErr <- fmt.Errorf("listen: %w", err)
		}
	}()

	select {
	case err := <-serverErr:
		slog.Error("server failed", "err", err)
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx)
	wg.Wait()
	slog.Info("shutdown complete")
}

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		slog.Error("env var required", "name", k)
		os.Exit(1)
	}
	return v
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
