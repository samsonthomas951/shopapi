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
	"github.com/samsonthomas951/shopapi/internal/events"
	"github.com/samsonthomas951/shopapi/internal/orders"
	"github.com/samsonthomas951/shopapi/internal/outbox"
	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
	"github.com/samsonthomas951/shopapi/internal/telemetry"
	"github.com/samsonthomas951/shopapi/internal/tlsutil"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := mustEnv("DATABASE_URL")
	invTarget := mustEnv("INVENTORY_GRPC")
	natsURL := mustEnv("NATS_URL")
	jwtSecret := mustEnv("JWT_SECRET")
	serviceName := mustEnv("SERVICE_NAME")
	tlsCert := mustEnv("TLS_CERT")
	tlsKey := mustEnv("TLS_KEY")
	tlsCA := mustEnv("TLS_CA")
	invServerName := envOr("INVENTORY_SERVER_NAME", "inventory")
	port := envOr("PORT", "9001")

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
	orders.InitMetrics()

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

	if err := bus.EnsureStream(ctx, events.StreamOrders, []string{"order.>"}); err != nil {
		slog.Error("ensure orders stream", "err", err)
		os.Exit(1)
	}

	invCreds, err := tlsutil.ClientCreds(tlsCert, tlsKey, tlsCA, invServerName)
	if err != nil {
		slog.Error("tls client creds", "err", err)
		os.Exit(1)
	}

	invClient, err := orders.NewGRPCInventoryClient(invTarget, invCreds, jwtSecret, serviceName)
	if err != nil {
		slog.Error("inventory client", "err", err)
		os.Exit(1)
	}
	defer invClient.Close()

	store := orders.NewStore(pool)

	sub := orders.NewSubscriber(store, invClient)
	stopSub, err := sub.Start(ctx, bus)
	if err != nil {
		slog.Error("subscribe to payments", "err", err)
		os.Exit(1)
	}
	defer stopSub()

	addr := ":" + port
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen", "err", err)
		os.Exit(1)
	}

	// Track every long-lived goroutine so shutdown waits for them to
	// drain before deferred Close()s on pool/bus run. Otherwise the
	// drainer can be holding a pool conn the moment we tear it down.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		outbox.Run(ctx, pool, bus, outbox.Defaults())
	}()

	srv := orders.NewServer(store, invClient)
	acl := auth.ACL{
		pb.Orders_CreateOrder_FullMethodName: {"gateway": true},
		pb.Orders_GetOrder_FullMethodName:    {"gateway": true},
		pb.Orders_ListOrders_FullMethodName:  {"gateway": true},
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
	pb.RegisterOrdersServer(grpcSrv, srv)
	reflection.Register(grpcSrv)

	serverErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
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
