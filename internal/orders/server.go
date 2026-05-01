package orders

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

type Server struct {
	pb.UnimplementedOrdersServer
	store     *Store
	inventory InventoryClient
}

func NewServer(store *Store, inv InventoryClient) *Server {
	return &Server{store: store, inventory: inv}
}

func (s *Server) CreateOrder(ctx context.Context, req *pb.CreateOrderRequest) (*pb.Order, error) {
	if req.GetCustomerId() == "" {
		return nil, status.Error(codes.InvalidArgument, "customer_id is required")
	}
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "product_id must be positive")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "quantity must be positive")
	}

	// Step 1: get the price from inventory.
	priceCents, err := s.inventory.GetPrice(ctx, req.GetProductId())
	if err != nil {
		return nil, mapInventoryErr(err)
	}

	// Step 2: reserve stock from inventory.
	if _, err := s.inventory.Reserve(ctx, req.GetProductId(), req.GetQuantity()); err != nil {
		return nil, mapInventoryErr(err)
	}

	// Step 3: persist the order.
	totalCents := priceCents * int64(req.GetQuantity())
	o, err := s.store.CreateOrder(ctx, req.GetCustomerId(), req.GetProductId(), req.GetQuantity(), totalCents)
	if err != nil {
		// At this point stock is reserved but the order failed to save.
		// Real systems would compensate (release stock). We'll add that
		// in Part 2 with the saga pattern.
		return nil, status.Errorf(codes.Internal, "create order: %v", err)
	}

	return toPB(o), nil
}

func (s *Server) GetOrder(ctx context.Context, req *pb.GetOrderRequest) (*pb.Order, error) {
	if req.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "id must be positive")
	}
	o, err := s.store.GetOrder(ctx, req.GetId())
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, status.Error(codes.NotFound, "order not found")
	case err != nil:
		return nil, status.Errorf(codes.Internal, "get order: %v", err)
	}
	return toPB(o), nil
}

func (s *Server) ListOrders(ctx context.Context, req *pb.ListOrdersRequest) (*pb.ListOrdersResponse, error) {
	rows, next, err := s.store.ListOrders(ctx, req.GetCustomerId(), req.GetLimit(), req.GetCursor())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list orders: %v", err)
	}
	out := make([]*pb.Order, len(rows))
	for i, o := range rows {
		out[i] = toPB(o)
	}
	return &pb.ListOrdersResponse{Orders: out, NextCursor: next}, nil
}

// mapInventoryErr translates errors from the inventory client into
// gRPC statuses appropriate for OUR (orders) callers.
func mapInventoryErr(err error) error {
	// status.Code(err) returns codes.Unknown for non-gRPC errors,
	// or the actual code if it came from a gRPC call.
	switch status.Code(err) {
	case codes.NotFound:
		return status.Error(codes.NotFound, "product not found")
	case codes.FailedPrecondition:
		return status.Error(codes.FailedPrecondition, "insufficient stock")
	case codes.InvalidArgument:
		return status.Errorf(codes.Internal, "inventory rejected request: %v", err)
	default:
		return status.Errorf(codes.Internal, "inventory call failed: %v", err)
	}
}

func toPB(o ordersDBRow) *pb.Order {
	return &pb.Order{
		Id:         o.ID,
		CustomerId: o.CustomerID,
		ProductId:  o.ProductID,
		Quantity:   o.Quantity,
		TotalCents: o.TotalCents,
		Status:     o.Status,
		CreatedAt:  o.CreatedAt.Time.UTC().Format(time.RFC3339),
	}
}
