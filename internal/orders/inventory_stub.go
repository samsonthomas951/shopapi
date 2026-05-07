package orders

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type stubInventory struct{}

func NewStubInventory() InventoryClient { return stubInventory{} }

func (stubInventory) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	return 0, status.Error(codes.Unimplemented, "stub")
}
func (stubInventory) Release(ctx context.Context, releaseID string, productID int64, qty int32) (int32, error) {
	return 0, status.Error(codes.Unimplemented, "stub")
}
func (stubInventory) GetPrice(ctx context.Context, productID int64) (int64, error) {
	return 0, status.Error(codes.Unimplemented, "stub")
}
