package orders

import (
	"context"
	"fmt"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/samsonthomas951/shopapi/internal/auth"
	pb "github.com/samsonthomas951/shopapi/internal/pb/inventoryv1"
)

type grpcInventory struct {
	conn   *grpc.ClientConn
	client pb.InventoryClient
}

func NewGRPCInventoryClient(target string, creds credentials.TransportCredentials, jwtSecret, serviceName string) (*grpcInventory, error) {
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(creds),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		grpc.WithUnaryInterceptor(auth.UnaryClientInterceptor([]byte(jwtSecret), serviceName)),
	)
	if err != nil {
		return nil, fmt.Errorf("dial inventory: %w", err)
	}
	return &grpcInventory{conn: conn, client: pb.NewInventoryClient(conn)}, nil
}

func (c *grpcInventory) Close() error { return c.conn.Close() }

func (c *grpcInventory) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	resp, err := c.client.Reserve(ctx, &pb.ReserveRequest{
		ProductId: productID,
		Quantity:  qty,
	})
	if err != nil {
		return 0, err
	}
	return resp.GetRemainingStock(), nil
}

func (c *grpcInventory) Release(ctx context.Context, releaseID string, productID int64, qty int32) (int32, error) {
	resp, err := c.client.Release(ctx, &pb.ReleaseRequest{
		ProductId: productID,
		Quantity:  qty,
		ReleaseId: releaseID,
	})
	if err != nil {
		return 0, err
	}
	return resp.GetRemainingStock(), nil
}

func (c *grpcInventory) GetPrice(ctx context.Context, productID int64) (int64, error) {
	resp, err := c.client.GetProduct(ctx, &pb.GetProductRequest{Id: productID})
	if err != nil {
		return 0, err
	}
	return resp.GetPriceCents(), nil
}
