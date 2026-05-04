package orders

import "context"

type InventoryClient interface {
	Reserve(ctx context.Context, productID int64, qty int32) (remaining int32, err error)
	Release(ctx context.Context, productID int64, qty int32) (remaining int32, err error)
	GetPrice(ctx context.Context, productID int64) (priceCents int64, err error)
}
