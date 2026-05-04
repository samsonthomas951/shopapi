package orders

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/samsonthomas951/shopapi/internal/events"
	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

type Server struct {
	pb.UnimplementedOrdersServer
	store     *Store
	inventory InventoryClient
	bus       *events.Bus
}

func NewServer(store *Store, inv InventoryClient, bus *events.Bus) *Server {
	return &Server{store: store, inventory: inv, bus: bus}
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

	priceCents, err := s.inventory.GetPrice(ctx, req.GetProductId())
	if err != nil {
		return nil, mapInventoryErr(err)
	}

	if _, err := s.inventory.Reserve(ctx, req.GetProductId(), req.GetQuantity()); err != nil {
		return nil, mapInventoryErr(err)
	}

	totalCents := priceCents * int64(req.GetQuantity())
	o, err := s.store.CreateOrder(ctx, req.GetCustomerId(), req.GetProductId(), req.GetQuantity(), totalCents)
	if err != nil {
		// Compensate: release the stock we just reserved. Best effort —
		// if this fails we log and move on. A periodic reconciliation
		// job (out of scope here) would catch leaked reservations.
		if _, relErr := s.inventory.Release(ctx, req.GetProductId(), req.GetQuantity()); relErr != nil {
			slog.ErrorContext(ctx, "failed to compensate stock after order write failure",
				"err", relErr, "product_id", req.GetProductId(), "qty", req.GetQuantity())
		}
		return nil, status.Errorf(codes.Internal, "create order: %v", err)
	}

	// Publish order.created. If the publish fails we have a problem:
	// the order exists in our DB but no downstream service knows.
	// In production you'd use the transactional outbox pattern — write
	// the event to a `outbox` table inside the same DB transaction as
	// the order, then have a separate publisher drain it. For this
	// tutorial we publish best-effort and log on failure; a periodic
	// "find pending_payment orders older than 5 minutes" job would
	// catch stragglers.
	evt := events.OrderCreated{
		EventEnvelope: events.EventEnvelope{
			EventID:    events.NewID(),
			Version:    1,
			Source:     "orders",
			OccurredAt: time.Now().UTC(),
		},
		OrderID:    o.ID,
		CustomerID: o.CustomerID,
		ProductID:  o.ProductID,
		Quantity:   o.Quantity,
		TotalCents: o.TotalCents,
	}
	if err := s.bus.Publish(ctx, events.SubjectOrderCreated, evt); err != nil {
		slog.ErrorContext(ctx, "publish order.created failed",
			"err", err, "order_id", o.ID)
		// Do not fail the response — the order is real. A reconciler
		// would re-publish later.
	} else {
		slog.InfoContext(ctx, "published order.created", "order_id", o.ID)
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

func mapInventoryErr(err error) error {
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
