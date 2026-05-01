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
	slog.Info("connected to db")

	addr := ":" + port
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen", "err", err)
		os.Exit(1)
	}

	store := orders.NewStore(pool)
	srv := orders.NewServer(store, orders.NewStubInventory())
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
	slog.Info("graceful stop...")
	grpcSrv.GracefulStop()
	slog.Info("shutdown complete")
}
