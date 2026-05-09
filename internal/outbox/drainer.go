package outbox

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/samsonthomas951/shopapi/internal/events"
)

const tracerName = "github.com/samsonthomas951/shopapi/internal/outbox"

type Options struct {
	BatchSize    int
	PollInterval time.Duration
	// MaxAttempts caps how many times we'll retry publishing one row
	// before parking it. Past this, the row stops being selected by the
	// drainer; an out-of-band tool can inspect / replay / delete.
	MaxAttempts int
}

func Defaults() Options {
	return Options{BatchSize: 50, PollInterval: 250 * time.Millisecond, MaxAttempts: 10}
}

// Run drains the outbox until ctx is cancelled. Multiple replicas can run
// concurrently — `FOR UPDATE SKIP LOCKED` lets each batch lease a disjoint
// set of rows without coordination.
func Run(ctx context.Context, pool *pgxpool.Pool, bus *events.Bus, opts Options) {
	if opts.BatchSize <= 0 || opts.PollInterval <= 0 || opts.MaxAttempts <= 0 {
		opts = Defaults()
	}
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := drainOnce(ctx, pool, bus, opts.BatchSize, opts.MaxAttempts)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.WarnContext(ctx, "outbox drain", "err", err)
		}
		if n == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(opts.PollInterval):
			}
		}
	}
}

func drainOnce(ctx context.Context, pool *pgxpool.Pool, bus *events.Bus, batchSize, maxAttempts int) (int, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	// Skip rows that have already failed too many times — they're parked
	// for manual triage. Without this a poison message is retried every
	// poll forever, hiding healthy traffic in the failure log.
	rows, err := tx.Query(ctx,
		`SELECT id, subject, payload FROM outbox
		 WHERE published_at IS NULL AND attempts < $2
		 ORDER BY id
		 LIMIT $1
		 FOR UPDATE SKIP LOCKED`,
		batchSize, maxAttempts,
	)
	if err != nil {
		return 0, err
	}
	type job struct {
		id      int64
		subject string
		payload []byte
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err := rows.Scan(&j.id, &j.subject, &j.payload); err != nil {
			rows.Close()
			return 0, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(jobs) == 0 {
		return 0, tx.Commit(ctx)
	}

	tr := otel.Tracer(tracerName)
	for _, j := range jobs {
		// Restore the producer's trace context from the persisted envelope so
		// the publish span links into the original request.
		carrier := events.ExtractCarrier(j.payload)
		parentCtx := otel.GetTextMapPropagator().Extract(ctx, carrier)
		msgCtx, span := tr.Start(parentCtx, "outbox.publish "+j.subject,
			trace.WithSpanKind(trace.SpanKindProducer),
			trace.WithAttributes(
				attribute.String("messaging.system", "nats"),
				attribute.String("messaging.destination.name", j.subject),
				attribute.Int64("outbox.id", j.id),
			),
		)

		if _, pubErr := bus.JS().Publish(msgCtx, j.subject, j.payload); pubErr != nil {
			span.RecordError(pubErr)
			span.SetStatus(codes.Error, pubErr.Error())
			span.End()
			if _, e := tx.Exec(ctx,
				`UPDATE outbox SET attempts = attempts + 1, last_error = $2 WHERE id = $1`,
				j.id, pubErr.Error(),
			); e != nil {
				return 0, e
			}
			continue
		}
		span.End()
		if _, e := tx.Exec(ctx,
			`UPDATE outbox SET published_at = NOW() WHERE id = $1`,
			j.id,
		); e != nil {
			return 0, e
		}
	}
	return len(jobs), tx.Commit(ctx)
}
