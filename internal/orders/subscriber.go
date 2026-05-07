package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/samsonthomas951/shopapi/internal/events"
)

const tracerName = "github.com/samsonthomas951/shopapi/internal/orders"

type Subscriber struct {
	store     *Store
	inventory InventoryClient
}

func NewSubscriber(store *Store, inv InventoryClient) *Subscriber {
	return &Subscriber{store: store, inventory: inv}
}

func (s *Subscriber) Start(ctx context.Context, bus *events.Bus) (func(), error) {
	stop1, err := bus.Subscribe(ctx,
		events.StreamPayments,
		"orders-payment-succeeded",
		events.SubjectPaymentSucceeded,
		s.handlePaymentSucceeded,
	)
	if err != nil {
		return nil, fmt.Errorf("subscribe payment.succeeded: %w", err)
	}
	stop2, err := bus.Subscribe(ctx,
		events.StreamPayments,
		"orders-payment-failed",
		events.SubjectPaymentFailed,
		s.handlePaymentFailed,
	)
	if err != nil {
		stop1()
		return nil, fmt.Errorf("subscribe payment.failed: %w", err)
	}
	return func() { stop1(); stop2() }, nil
}

func (s *Subscriber) handlePaymentSucceeded(ctx context.Context, data []byte) error {
	tr := otel.Tracer(tracerName)
	ctx, span := tr.Start(ctx, "saga.payment_succeeded")
	defer span.End()

	var evt events.PaymentSucceeded
	if err := json.Unmarshal(data, &evt); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "unmarshal")
		slog.ErrorContext(ctx, "bad payment.succeeded payload", "err", err)
		return nil
	}
	span.SetAttributes(attribute.Int64("order.id", evt.OrderID))

	cur, err := s.store.GetOrder(ctx, evt.OrderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			slog.WarnContext(ctx, "payment.succeeded for unknown order, acking",
				"order_id", evt.OrderID)
			span.SetStatus(codes.Error, "unknown order")
			return nil
		}
		return fmt.Errorf("get order: %w", err)
	}
	if cur.Status == "paid" {
		slog.InfoContext(ctx, "order already paid, skipping",
			"order_id", evt.OrderID)
		span.AddEvent("already_paid_skipped")
		return nil
	}
	if cur.Status == "cancelled" {
		slog.WarnContext(ctx, "payment.succeeded for cancelled order — refund needed (out of scope)",
			"order_id", evt.OrderID)
		span.SetStatus(codes.Error, "succeeded for cancelled order")
		return nil
	}

	if _, err := s.store.UpdateStatus(ctx, evt.OrderID, "paid"); err != nil {
		span.RecordError(err)
		return fmt.Errorf("update status: %w", err)
	}
	slog.InfoContext(ctx, "order marked paid", "order_id", evt.OrderID)
	return nil
}

func (s *Subscriber) handlePaymentFailed(ctx context.Context, data []byte) error {
	tr := otel.Tracer(tracerName)
	ctx, span := tr.Start(ctx, "saga.payment_failed")
	defer span.End()

	var evt events.PaymentFailed
	if err := json.Unmarshal(data, &evt); err != nil {
		span.RecordError(err)
		slog.ErrorContext(ctx, "bad payment.failed payload", "err", err)
		return nil
	}
	span.SetAttributes(
		attribute.Int64("order.id", evt.OrderID),
		attribute.String("payment.failure_reason", evt.Reason),
	)

	cur, err := s.store.GetOrder(ctx, evt.OrderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			slog.WarnContext(ctx, "payment.failed for unknown order, acking",
				"order_id", evt.OrderID)
			return nil
		}
		return fmt.Errorf("get order: %w", err)
	}
	if cur.Status == "cancelled" {
		span.AddEvent("already_cancelled_skipped")
		return nil
	}
	if cur.Status == "paid" {
		slog.ErrorContext(ctx, "payment.failed for already-paid order, ignoring",
			"order_id", evt.OrderID)
		span.SetStatus(codes.Error, "failed for paid order")
		return nil
	}

	// Compensation step: release stock. The release_id is order-scoped so
	// JetStream redelivery of the same payment.failed event dedupes —
	// inventory.Release will see the second insert as a no-op.
	releaseID := fmt.Sprintf("order-%d-payment-failed", evt.OrderID)
	releaseCtx, releaseSpan := tr.Start(ctx, "saga.release_stock")
	if _, err := s.inventory.Release(releaseCtx, releaseID, evt.ProductID, evt.Quantity); err != nil {
		releaseSpan.RecordError(err)
		releaseSpan.End()
		return fmt.Errorf("release stock: %w", err)
	}
	releaseSpan.End()

	if _, err := s.store.UpdateStatus(ctx, evt.OrderID, "cancelled"); err != nil {
		span.RecordError(err)
		return fmt.Errorf("update status to cancelled: %w", err)
	}
	slog.InfoContext(ctx, "order cancelled, stock released",
		"order_id", evt.OrderID, "product_id", evt.ProductID, "qty", evt.Quantity)
	return nil
}
