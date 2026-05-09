package orders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/samsonthomas951/shopapi/internal/auth"
	"github.com/samsonthomas951/shopapi/internal/events"
	"github.com/samsonthomas951/shopapi/internal/outbox"
	pb "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

// defaultInventoryTimeout caps a single inventory RPC. Without this an
// inventory hang would stall an order request forever (and hold the
// stock reservation open).
const defaultInventoryTimeout = 2 * time.Second

type Server struct {
	pb.UnimplementedOrdersServer
	store            *Store
	inventory        InventoryClient
	inventoryTimeout time.Duration
}

func NewServer(store *Store, inv InventoryClient) *Server {
	return &Server{store: store, inventory: inv, inventoryTimeout: defaultInventoryTimeout}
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

	priceCents, err := s.invGetPrice(ctx, req.GetProductId())
	if err != nil {
		recordCreateOrder(ctx, "inventory_lookup_failed")
		return nil, mapInventoryErr(err)
	}

	if _, err := s.invReserve(ctx, req.GetProductId(), req.GetQuantity()); err != nil {
		recordCreateOrder(ctx, "reserve_failed")
		return nil, mapInventoryErr(err)
	}

	// Stable id for the (potential) rollback Release. Per-request, so a
	// retried client request gets a fresh id with a fresh reservation.
	rollbackReleaseID := fmt.Sprintf("rollback-%s", events.NewID())

	totalCents := priceCents * int64(req.GetQuantity())

	o, err := s.createOrderWithOutbox(ctx, req.GetCustomerId(), req.GetProductId(), req.GetQuantity(), totalCents)
	if err != nil {
		// The DB tx rolled back, so the order does not exist. Release the
		// stock we reserved before opening the tx. Best effort — a periodic
		// reconciler (out of scope) would catch any leak.
		if _, relErr := s.invRelease(ctx, rollbackReleaseID, req.GetProductId(), req.GetQuantity()); relErr != nil {
			slog.ErrorContext(ctx, "failed to compensate stock after order tx failure",
				"err", relErr, "product_id", req.GetProductId(), "qty", req.GetQuantity())
		}
		recordCreateOrder(ctx, "tx_failed")
		return nil, status.Errorf(codes.Internal, "create order: %v", err)
	}
	slog.InfoContext(ctx, "order created and outbox written", "order_id", o.ID)
	recordCreateOrder(ctx, "ok")

	return toPB(o), nil
}

func recordCreateOrder(ctx context.Context, result string) {
	if ordersCreated == nil {
		return
	}
	ordersCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

// createOrderWithOutbox inserts the order row and the order.created outbox
// row in one transaction. Either both commit or neither does — no more
// "DB row exists, NATS never heard about it" gap.
func (s *Server) createOrderWithOutbox(ctx context.Context, customerID string, productID int64, qty int32, totalCents int64) (ordersDBRow, error) {
	tx, err := s.store.Pool().BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ordersDBRow{}, err
	}
	defer tx.Rollback(ctx)

	o, err := s.store.CreateOrderTx(ctx, tx, customerID, productID, qty, totalCents)
	if err != nil {
		return ordersDBRow{}, err
	}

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
	if err := outbox.Write(ctx, tx, events.SubjectOrderCreated, evt); err != nil {
		return ordersDBRow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ordersDBRow{}, err
	}
	return o, nil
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
	// Defense in depth: even if a future gateway forgets to enforce
	// ownership, the order service refuses to surface another tenant's
	// row. NotFound (not PermissionDenied) avoids an existence oracle.
	if sub, ok := auth.UserSubjectFromIncoming(ctx); ok && sub != o.CustomerID {
		return nil, status.Error(codes.NotFound, "order not found")
	}
	return toPB(o), nil
}

func (s *Server) ListOrders(ctx context.Context, req *pb.ListOrdersRequest) (*pb.ListOrdersResponse, error) {
	customer := req.GetCustomerId()
	// If the caller forwarded an authenticated user subject, force the
	// filter to that subject — never let one tenant list another's
	// orders, regardless of what the request says.
	if sub, ok := auth.UserSubjectFromIncoming(ctx); ok {
		customer = sub
	}
	rows, next, err := s.store.ListOrders(ctx, customer, req.GetLimit(), req.GetCursor())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list orders: %v", err)
	}
	out := make([]*pb.Order, len(rows))
	for i, o := range rows {
		out[i] = toPB(o)
	}
	return &pb.ListOrdersResponse{Orders: out, NextCursor: next}, nil
}

// invGetPrice / invReserve / invRelease wrap inventory calls with a
// per-RPC deadline so an upstream hang can't stall the order request
// (and hold the stock reservation) indefinitely.
func (s *Server) invGetPrice(ctx context.Context, productID int64) (int64, error) {
	cctx, cancel := context.WithTimeout(ctx, s.inventoryTimeout)
	defer cancel()
	return s.inventory.GetPrice(cctx, productID)
}

func (s *Server) invReserve(ctx context.Context, productID int64, qty int32) (int32, error) {
	cctx, cancel := context.WithTimeout(ctx, s.inventoryTimeout)
	defer cancel()
	return s.inventory.Reserve(cctx, productID, qty)
}

func (s *Server) invRelease(ctx context.Context, releaseID string, productID int64, qty int32) (int32, error) {
	cctx, cancel := context.WithTimeout(ctx, s.inventoryTimeout)
	defer cancel()
	return s.inventory.Release(cctx, releaseID, productID, qty)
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
