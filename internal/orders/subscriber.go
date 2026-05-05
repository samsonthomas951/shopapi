package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/samsonthomas951/shopapi/internal/events"
)

// Subscriber wires the orders service's event-handling logic.
type Subscriber struct {
	store     *Store
	inventory InventoryClient
}

func NewSubscriber(store *Store, inv InventoryClient) *Subscriber {
	return &Subscriber{store: store, inventory: inv}
}

// Start registers consumers for payment.succeeded and payment.failed.
// Returns a function to stop them gracefully.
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
	var evt events.PaymentSucceeded
	if err := json.Unmarshal(data, &evt); err != nil {
		slog.ErrorContext(ctx, "bad payment.succeeded payload", "err", err)
		return nil // ack: malformed
	}

	// Idempotent check: if already paid, do nothing.
	cur, err := s.store.GetOrder(ctx, evt.OrderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			slog.WarnContext(ctx, "payment.succeeded for unknown order, acking",
				"order_id", evt.OrderID)
			return nil
		}
		return fmt.Errorf("get order: %w", err)
	}
	if cur.Status == "paid" {
		slog.InfoContext(ctx, "order already paid, skipping",
			"order_id", evt.OrderID)
		return nil
	}
	if cur.Status == "cancelled" {
		slog.WarnContext(ctx, "payment.succeeded for cancelled order — refund needed (out of scope)",
			"order_id", evt.OrderID)
		return nil // ack: a real system would issue a refund here
	}

	if _, err := s.store.UpdateStatus(ctx, evt.OrderID, "paid"); err != nil {
		return fmt.Errorf("update status: %w", err)
	}
	slog.InfoContext(ctx, "order marked paid", "order_id", evt.OrderID)
	return nil
}

func (s *Subscriber) handlePaymentFailed(ctx context.Context, data []byte) error {
	var evt events.PaymentFailed
	if err := json.Unmarshal(data, &evt); err != nil {
		slog.ErrorContext(ctx, "bad payment.failed payload", "err", err)
		return nil
	}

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
		slog.InfoContext(ctx, "order already cancelled, skipping",
			"order_id", evt.OrderID)
		return nil
	}
	if cur.Status == "paid" {
		// Shouldn't happen, but if it does, log loudly and don't compensate.
		slog.ErrorContext(ctx, "payment.failed for already-paid order, ignoring",
			"order_id", evt.OrderID)
		return nil
	}

	// SAGA COMPENSATION: release the stock that was reserved at create time.
	// This is the heart of the pattern: the original "reserve stock" action
	// is undone by an explicit compensating action.
	if _, err := s.inventory.Release(ctx, evt.ProductID, evt.Quantity); err != nil {
		// Failure here means stock leak. We return the error so JetStream
		// retries. Real systems would alert + reconcile via a periodic job.
		return fmt.Errorf("release stock: %w", err)
	}

	if _, err := s.store.UpdateStatus(ctx, evt.OrderID, "cancelled"); err != nil {
		// Stock has been released but status update failed. The next
		// retry will see status != cancelled and call Release again,
		// double-releasing. We need to handle this — see the comment below.
		return fmt.Errorf("update status to cancelled: %w", err)
	}
	slog.InfoContext(ctx, "order cancelled, stock released",
		"order_id", evt.OrderID, "product_id", evt.ProductID, "qty", evt.Quantity)
	return nil
}
