package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/samsonthomas951/shopapi/internal/dbpool"
	"github.com/samsonthomas951/shopapi/internal/events"
	"github.com/samsonthomas951/shopapi/internal/outbox"
	"github.com/samsonthomas951/shopapi/internal/payments"
	"github.com/samsonthomas951/shopapi/internal/telemetry"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := mustEnv("DATABASE_URL")
	natsURL := mustEnv("NATS_URL")

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	otelShutdown, err := telemetry.Setup(ctx, "payments")
	if err != nil {
		slog.Error("telemetry", "err", err)
		os.Exit(1)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelShutdown(c)
	}()
	metricsShutdown, err := telemetry.SetupMetrics(ctx, "payments")
	if err != nil {
		slog.Error("metrics", "err", err)
		os.Exit(1)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = metricsShutdown(c)
	}()
	payments.InitMetrics()

	pool, err := dbpool.New(ctx, dsn)
	if err != nil {
		slog.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	bus, err := events.Connect(ctx, natsURL)
	if err != nil {
		slog.Error("nats", "err", err)
		os.Exit(1)
	}
	defer bus.Close()

	if err := bus.EnsureStream(ctx, events.StreamPayments, []string{"payment.>"}); err != nil {
		slog.Error("ensure payments stream", "err", err)
		os.Exit(1)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		outbox.Run(ctx, pool, bus, outbox.Defaults())
	}()

	proc := payments.NewProcessor(pool)

	stop1, err := bus.Subscribe(ctx,
		events.StreamOrders,
		"payments-order-created",
		events.SubjectOrderCreated,
		func(ctx context.Context, data []byte) error {
			var evt events.OrderCreated
			if err := json.Unmarshal(data, &evt); err != nil {
				slog.ErrorContext(ctx, "bad order.created payload", "err", err)
				return nil
			}
			return proc.HandleOrderCreated(ctx, evt)
		},
	)
	if err != nil {
		slog.Error("subscribe", "err", err)
		os.Exit(1)
	}
	defer stop1()
	slog.Info("subscribed to order.created")

	<-ctx.Done()
	wg.Wait()
	slog.Info("shutdown")
}

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		slog.Error("env var required", "name", k)
		os.Exit(1)
	}
	return v
}
