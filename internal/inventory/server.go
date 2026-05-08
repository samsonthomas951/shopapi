package inventory

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/samsonthomas951/shopapi/internal/pb/inventoryv1"
)

type Server struct {
	pb.UnimplementedInventoryServer
	store *Store
}

func NewServer(store *Store) *Server {
	return &Server{store: store}
}

func (s *Server) GetProduct(ctx context.Context, req *pb.GetProductRequest) (*pb.Product, error) {
	if req.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "id must be positive")
	}
	p, err := s.store.GetProduct(ctx, req.GetId())
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, status.Error(codes.NotFound, "product not found")
	case err != nil:
		return nil, status.Errorf(codes.Internal, "get product: %v", err)
	}
	return &pb.Product{
		Id:         p.ID,
		Sku:        p.Sku,
		Name:       p.Name,
		PriceCents: p.PriceCents,
		Stock:      p.Stock,
	}, nil
}

func (s *Server) Reserve(ctx context.Context, req *pb.ReserveRequest) (*pb.ReserveResponse, error) {
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "product_id must be positive")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "quantity must be positive")
	}
	remaining, err := s.store.Reserve(ctx, req.GetProductId(), req.GetQuantity())
	switch {
	case errors.Is(err, ErrNotFound):
		recordReserve(ctx, "not_found")
		return nil, status.Error(codes.NotFound, "product not found")
	case errors.Is(err, ErrInsufficientStock):
		recordReserve(ctx, "insufficient_stock")
		return nil, status.Error(codes.FailedPrecondition, "insufficient stock")
	case err != nil:
		recordReserve(ctx, "error")
		return nil, status.Errorf(codes.Internal, "reserve: %v", err)
	}
	recordReserve(ctx, "ok")
	return &pb.ReserveResponse{RemainingStock: remaining}, nil
}

func (s *Server) Release(ctx context.Context, req *pb.ReleaseRequest) (*pb.ReleaseResponse, error) {
	if req.GetProductId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "product_id must be positive")
	}
	if req.GetQuantity() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "quantity must be positive")
	}
	if req.GetReleaseId() == "" {
		return nil, status.Error(codes.InvalidArgument, "release_id is required")
	}
	remaining, err := s.store.Release(ctx, req.GetReleaseId(), req.GetProductId(), req.GetQuantity())
	switch {
	case errors.Is(err, ErrNotFound):
		recordRelease(ctx, "not_found")
		return nil, status.Error(codes.NotFound, "product not found")
	case err != nil:
		recordRelease(ctx, "error")
		return nil, status.Errorf(codes.Internal, "release: %v", err)
	}
	recordRelease(ctx, "ok")
	return &pb.ReleaseResponse{RemainingStock: remaining}, nil
}

func recordReserve(ctx context.Context, result string) {
	if reserveTotal == nil {
		return
	}
	reserveTotal.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func recordRelease(ctx context.Context, result string) {
	if releaseTotal == nil {
		return
	}
	releaseTotal.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}
