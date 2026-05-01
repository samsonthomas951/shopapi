package orders

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// stubInventory is a placeholder used only in this commit. Commit 6
// replaces it with a real gRPC client.
type stubInventory struct{}

func NewStubInventory() InventoryClient {
	return stubInventory{}
}

func (stubInventory) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	return 0, status.Error(codes.Unimplemented, "inventory client not wired up yet (commit 6)")
}

func (stubInventory) GetPrice(ctx context.Context, productID int64) (int64, error) {
	return 0, status.Error(codes.Unimplemented, "inventory client not wired up yet (commit 6)")
}
