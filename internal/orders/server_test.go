package orders

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

// hangingInventory blocks every call until ctx is cancelled — lets us
// assert the orders server enforces its own per-RPC deadline.
type hangingInventory struct{}

func (hangingInventory) Reserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}
func (hangingInventory) Release(ctx context.Context, releaseID string, productID int64, qty int32) (int32, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}
func (hangingInventory) GetPrice(ctx context.Context, productID int64) (int64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func TestCreateOrderTimesOutOnInventoryHang(t *testing.T) {
	s := &Server{
		store:            nil,
		inventory:        hangingInventory{},
		inventoryTimeout: 50 * time.Millisecond,
	}

	start := time.Now()
	_, err := s.CreateOrder(context.Background(), &pb.CreateOrderRequest{
		CustomerId: "c1",
		ProductId:  1,
		Quantity:   1,
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	// Inventory hang is mapped via mapInventoryErr — DeadlineExceeded
	// has no explicit case so it falls through to Internal. The point
	// of the test is that we returned promptly, not after the request
	// context's default deadline (which is none in this test).
	if elapsed > 500*time.Millisecond {
		t.Fatalf("took %v, expected < 500ms (per-RPC timeout was 50ms)", elapsed)
	}
	// The underlying error is context.DeadlineExceeded; mapInventoryErr
	// converts that to a generic Internal status. Either is acceptable
	// — what matters is "fast failure".
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Internal, codes.DeadlineExceeded:
			// expected
		default:
			t.Fatalf("unexpected status code %v: %v", st.Code(), err)
		}
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected error: %v", err)
	}
}
