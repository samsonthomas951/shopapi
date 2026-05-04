package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/samsonthomas951/shopapi/internal/dbpool"
	"github.com/samsonthomas951/shopapi/internal/events"
	"github.com/samsonthomas951/shopapi/internal/payments"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		slog.Error("NATS_URL is required")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := dbpool.New(ctx, dsn)
	if err != nil {
		slog.Error("db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	slog.Info("connected to db")

	bus, err := events.Connect(ctx, natsURL)
	if err != nil {
		slog.Error("nats", "err", err)
		os.Exit(1)
	}
	defer bus.Close()

	// Payments produces payment.* events. We declare its stream here.
	if err := bus.EnsureStream(ctx, events.StreamPayments, []string{"payment.>"}); err != nil {
		slog.Error("ensure payments stream", "err", err)
		os.Exit(1)
	}
	slog.Info("payments stream ready")

	proc := payments.NewProcessor(pool, bus)

	// Subscribe to order.created on the ORDERS stream.
	stop1, err := bus.Subscribe(ctx,
		events.StreamOrders,
		"payments-order-created", // durable consumer name
		events.SubjectOrderCreated,
		func(ctx context.Context, data []byte) error {
			var evt events.OrderCreated
			if err := json.Unmarshal(data, &evt); err != nil {
				slog.ErrorContext(ctx, "bad order.created payload", "err", err)
				return nil // ack: don't retry malformed messages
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
	slog.Info("shutdown")
}
