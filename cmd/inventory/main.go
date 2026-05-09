package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"github.com/samsonthomas951/shopapi/internal/auth"
	"github.com/samsonthomas951/shopapi/internal/dbpool"
	"github.com/samsonthomas951/shopapi/internal/inventory"
	pb "github.com/samsonthomas951/shopapi/internal/pb/inventoryv1"
	"github.com/samsonthomas951/shopapi/internal/telemetry"
	"github.com/samsonthomas951/shopapi/internal/tlsutil"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := mustEnv("DATABASE_URL")
	jwtSecret := mustEnv("JWT_SECRET")
	serviceName := mustEnv("SERVICE_NAME")
	tlsCert := mustEnv("TLS_CERT")
	tlsKey := mustEnv("TLS_KEY")
	tlsCA := mustEnv("TLS_CA")
	port := envOr("PORT", "9002")

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	otelShutdown, err := telemetry.Setup(ctx, serviceName)
	if err != nil {
		slog.Error("telemetry", "err", err)
		os.Exit(1)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otelShutdown(c)
	}()
	metricsShutdown, err := telemetry.SetupMetrics(ctx, serviceName)
	if err != nil {
		slog.Error("metrics", "err", err)
		os.Exit(1)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = metricsShutdown(c)
	}()
	inventory.InitMetrics()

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

	acl := auth.ACL{
		pb.Inventory_GetProduct_FullMethodName: {"orders": true},
		pb.Inventory_Reserve_FullMethodName:    {"orders": true},
		pb.Inventory_Release_FullMethodName:    {"orders": true},
	}
	srvCreds, err := tlsutil.ServerCreds(tlsCert, tlsKey, tlsCA)
	if err != nil {
		slog.Error("tls server creds", "err", err)
		os.Exit(1)
	}
	grpcSrv := grpc.NewServer(
		grpc.Creds(srvCreds),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.UnaryInterceptor(auth.UnaryServerInterceptor([]byte(jwtSecret), acl)),
	)
	pb.RegisterInventoryServer(grpcSrv, inventory.NewServer(inventory.NewStore(pool)))
	reflection.Register(grpcSrv)

	var wg sync.WaitGroup
	serverErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		slog.Info("inventory grpc serving", "addr", addr)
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
