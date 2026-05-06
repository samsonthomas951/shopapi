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
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/samsonthomas951/shopapi/internal/events"
	db "github.com/samsonthomas951/shopapi/internal/payments/db"
)

const tracerName = "github.com/samsonthomas951/shopapi/internal/payments"

type Processor struct {
	pool *pgxpool.Pool
	q    *db.Queries
	bus  *events.Bus
}

func NewProcessor(pool *pgxpool.Pool, bus *events.Bus) *Processor {
	return &Processor{pool: pool, q: db.New(pool), bus: bus}
}

func (p *Processor) HandleOrderCreated(ctx context.Context, evt events.OrderCreated) error {
	tr := otel.Tracer(tracerName)
	ctx, span := tr.Start(ctx, "payments.process_order")
	defer span.End()

	span.SetAttributes(
		attribute.Int64("order.id", evt.OrderID),
		attribute.Int64("amount.cents", evt.TotalCents),
	)

	if existing, err := p.q.GetPaymentByOrderID(ctx, evt.OrderID); err == nil {
		span.AddEvent("already_processed",
			trace.WithAttributes(attribute.String("existing_status", existing.Status)))
		slog.InfoContext(ctx, "payment already exists, skipping",
			"order_id", evt.OrderID, "existing_status", existing.Status)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		span.RecordError(err)
		return fmt.Errorf("check existing payment: %w", err)
	}

	success := evt.TotalCents%2 == 1
	processorPaymentID := uuid.NewString()
	span.SetAttributes(attribute.Bool("payment.success", success))

	var statusStr, reason string
	if success {
		statusStr = "succeeded"
	} else {
		statusStr = "failed"
		reason = "insufficient_funds"
	}

	_, err := p.q.CreatePayment(ctx, db.CreatePaymentParams{
		OrderID:       evt.OrderID,
		PaymentID:     processorPaymentID,
		AmountCents:   evt.TotalCents,
		Status:        statusStr,
		FailureReason: reason,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
			span.AddEvent("concurrent_duplicate")
			return nil
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, "insert payment")
		return fmt.Errorf("insert payment: %w", err)
	}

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
			span.RecordError(err)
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
			span.RecordError(err)
			return fmt.Errorf("publish payment.failed: %w", err)
		}
	}

	slog.InfoContext(ctx, "payment processed",
		"order_id", evt.OrderID, "status", statusStr,
		"amount_cents", evt.TotalCents)
	return nil
}
