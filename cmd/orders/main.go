package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"github.com/samsonthomas951/shopapi/internal/dbpool"
	"github.com/samsonthomas951/shopapi/internal/events"
	"github.com/samsonthomas951/shopapi/internal/orders"
	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	invTarget := os.Getenv("INVENTORY_GRPC")
	if invTarget == "" {
		slog.Error("INVENTORY_GRPC is required")
		os.Exit(1)
	}
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		slog.Error("NATS_URL is required")
		os.Exit(1)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "9001"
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

	bus, err := events.Connect(ctx, natsURL)
	if err != nil {
		slog.Error("nats", "err", err)
		os.Exit(1)
	}
	defer bus.Close()

	// Ensure the ORDERS stream exists. Idempotent.
	if err := bus.EnsureStream(ctx, events.StreamOrders, []string{"order.>"}); err != nil {
		slog.Error("ensure stream", "err", err)
		os.Exit(1)
	}
	slog.Info("nats + stream ready")

	invClient, err := orders.NewGRPCInventoryClient(invTarget)
	if err != nil {
		slog.Error("inventory client", "err", err)
		os.Exit(1)
	}
	defer invClient.Close()

	addr := ":" + port
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen", "err", err)
		os.Exit(1)
	}

	store := orders.NewStore(pool)
	srv := orders.NewServer(store, invClient, bus)
	grpcSrv := grpc.NewServer()
	pb.RegisterOrdersServer(grpcSrv, srv)
	reflection.Register(grpcSrv)

	serverErr := make(chan error, 1)
	go func() {
		slog.Info("orders grpc serving", "addr", addr)
		if err := grpcSrv.Serve(lis); err != nil &&
			!errors.Is(err, grpc.ErrServerStopped) {
			serverErr <- fmt.Errorf("grpc serve: %w", err)
		}
	}()

	select {
	case err := <-serverErr:
		slog.Error("server failed", "err", err)
	case <-ctx.Done():
		slog.Info("shutdown signal received")
	}
	grpcSrv.GracefulStop()
	slog.Info("shutdown complete")
}
