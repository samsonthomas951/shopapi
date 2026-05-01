package orders

import "context"

// InventoryClient is the interface the orders service uses to talk
// to inventory. It's an interface (not a concrete *grpc.Client)
// so we can substitute a fake in tests.
type InventoryClient interface {
	Reserve(ctx context.Context, productID int64, qty int32) (remaining int32, err error)
	GetPrice(ctx context.Context, productID int64) (priceCents int64, err error)
}
