package payments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samsonthomas951/shopapi/internal/events"
	db "github.com/samsonthomas951/shopapi/internal/payments/db"
)

// Processor is the core of the payments service. It receives
// order.created events, processes them (idempotently), and publishes
// payment.succeeded or payment.failed.
type Processor struct {
	pool *pgxpool.Pool
	q    *db.Queries
	bus  *events.Bus
}

func NewProcessor(pool *pgxpool.Pool, bus *events.Bus) *Processor {
	return &Processor{
		pool: pool,
		q:    db.New(pool),
		bus:  bus,
	}
}

// HandleOrderCreated is the consumer callback. Returning an error causes
// JetStream to NAK and redeliver. Returning nil acks.
func (p *Processor) HandleOrderCreated(ctx context.Context, evt events.OrderCreated) error {
	// Idempotency: if a payment already exists for this order, ack and return.
	// (We're being called again for an event we already handled.)
	if existing, err := p.q.GetPaymentByOrderID(ctx, evt.OrderID); err == nil {
		slog.InfoContext(ctx, "payment already exists for order, skipping",
			"order_id", evt.OrderID, "existing_status", existing.Status)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check existing payment: %w", err)
	}

	// "Process" the payment. Real life: call out to Stripe.
	success := evt.TotalCents%2 == 1
	processorPaymentID := uuid.NewString()

	var (
		statusStr string
		reason    string
	)
	if success {
		statusStr = "succeeded"
	} else {
		statusStr = "failed"
		reason = "insufficient_funds" // mocked
	}

	// Persist the result. UNIQUE constraint on order_id means concurrent
	// duplicate deliveries can't both win.
	_, err := p.q.CreatePayment(ctx, db.CreatePaymentParams{
		OrderID:       evt.OrderID,
		PaymentID:     processorPaymentID,
		AmountCents:   evt.TotalCents,
		Status:        statusStr,
		FailureReason: reason,
	})
	if err != nil {
		// If the unique constraint fired, another delivery beat us to it.
		// That's fine — log and ack.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			slog.InfoContext(ctx, "concurrent duplicate processed by another worker, skipping",
				"order_id", evt.OrderID)
			return nil
		}
		return fmt.Errorf("insert payment: %w", err)
	}

	// Publish the outcome.
	if success {
		out := events.PaymentSucceeded{
			EventEnvelope: events.EventEnvelope{
				EventID:    events.NewID(),
				Version:    1,
				Source:     "payments",
				OccurredAt: time.Now().UTC(),
			},
			OrderID:     evt.OrderID,
			PaymentID:   processorPaymentID,
			AmountCents: evt.TotalCents,
		}
		if err := p.bus.Publish(ctx, events.SubjectPaymentSucceeded, out); err != nil {
			return fmt.Errorf("publish payment.succeeded: %w", err)
		}
	} else {
		out := events.PaymentFailed{
			EventEnvelope: events.EventEnvelope{
				EventID:    events.NewID(),
				Version:    1,
				Source:     "payments",
				OccurredAt: time.Now().UTC(),
			},
			OrderID:     evt.OrderID,
			Reason:      reason,
			AmountCents: evt.TotalCents,
			ProductID:   evt.ProductID,
			Quantity:    evt.Quantity,
		}
		if err := p.bus.Publish(ctx, events.SubjectPaymentFailed, out); err != nil {
			return fmt.Errorf("publish payment.failed: %w", err)
		}
	}

	slog.InfoContext(ctx, "payment processed",
		"order_id", evt.OrderID,
		"status", statusStr,
		"amount_cents", evt.TotalCents)
	return nil
}
