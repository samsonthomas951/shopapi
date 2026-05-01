package orders

import (
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "github.com/samsonthomas951/shopapi/internal/pb/inventoryv1"
)

// grpcInventory is the production InventoryClient — it dials the
// inventory service over gRPC.
type grpcInventory struct {
	conn   *grpc.ClientConn
	client pb.InventoryClient
}

// NewGRPCInventoryClient connects to the inventory service.
// The caller is responsible for calling Close() on shutdown.
//
// `target` is a gRPC target string. For the simplest case (TCP, no DNS-SD)
// it's just "host:port". In Docker Compose this is "inventory:9002"
// because Compose gives every service a hostname matching its name.
func NewGRPCInventoryClient(target string) (*grpcInventory, error) {
	// insecure.NewCredentials = no TLS. Fine for service mesh / private
	// network. Real prod with public hops needs TLS — we'll address in
	// Part 2 when we add inter-service auth.
	conn, err := grpc.NewClient(target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("dial inventory: %w", err)
	}
	return &grpcInventory{
		conn:   conn,
		client: pb.NewInventoryClient(conn),
	}, nil
}

func (c *grpcInventory) Close() error {
	return c.conn.Close()
}

func (c *grpcInventory) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	resp, err := c.client.Reserve(ctx, &pb.ReserveRequest{
		ProductId: productID,
		Quantity:  qty,
	})
	if err != nil {
		return 0, err // gRPC status preserved for callers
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
