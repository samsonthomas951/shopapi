// Package outbox implements the transactional-outbox pattern: events are
// written to a per-service `outbox` table inside the same DB transaction
// as the domain change, then a separate goroutine drains the table to
// NATS. This guarantees that a committed domain row always produces
// (eventually) a published event — and that an aborted transaction
// produces nothing.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/samsonthomas951/shopapi/internal/events"
)

// Write inserts an outbox row inside the caller's transaction. The row
// only becomes visible to the drainer once the caller commits — so a
// rollback drops the event with the rest of the work.
//
// `evt` must be a struct (or *struct) embedding events.EventEnvelope, the
// same shape that events.Bus.Publish accepts. The current trace context
// is injected into the envelope before serialization, exactly as the
// live publisher does, so consumers re-link the trace either way.
func Write(ctx context.Context, tx pgx.Tx, subject string, evt any) error {
	body, carrier, err := events.InjectCarrier(ctx, evt)
	if err != nil {
		return fmt.Errorf("inject carrier: %w", err)
	}
	carrierJSON, err := json.Marshal(carrier)
	if err != nil {
		return fmt.Errorf("marshal carrier: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO outbox (subject, payload, trace_carrier) VALUES ($1, $2, $3)`,
		subject, body, carrierJSON,
	); err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return nil
}
