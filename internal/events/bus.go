package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/samsonthomas951/shopapi/internal/events"

type Bus struct {
	nc *nats.Conn
	js jetstream.JetStream
}

func Connect(ctx context.Context, url string) (*Bus, error) {
	nc, err := nats.Connect(url,
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
		nats.Timeout(5*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("nats connect: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("jetstream new: %w", err)
	}
	return &Bus{nc: nc, js: js}, nil
}

func (b *Bus) Close()                  { b.nc.Close() }
func (b *Bus) JS() jetstream.JetStream { return b.js }

func (b *Bus) EnsureStream(ctx context.Context, name string, subjects []string) error {
	_, err := b.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      name,
		Subjects:  subjects,
		Retention: jetstream.LimitsPolicy,
		MaxAge:    7 * 24 * time.Hour,
		Storage:   jetstream.FileStorage,
	})
	if err != nil {
		return fmt.Errorf("ensure stream %s: %w", name, err)
	}
	return nil
}

// Publish wraps the JetStream publish in a span and injects the current
// trace context into the event envelope so consumers can resume the trace.
//
// `payload` must be either a *struct or struct value embedding EventEnvelope.
func (b *Bus) Publish(ctx context.Context, subject string, payload any) error {
	tr := otel.Tracer(tracerName)
	ctx, span := tr.Start(ctx, "publish "+subject,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "nats"),
			attribute.String("messaging.destination.name", subject),
		),
	)
	defer span.End()

	body, _, err := InjectCarrier(ctx, payload)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	if _, err := b.js.Publish(ctx, subject, body); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("publish %s: %w", subject, err)
	}
	return nil
}

type HandlerFunc func(ctx context.Context, data []byte) error

// Subscribe creates (or reuses) a durable consumer.
//
// On each delivery, we extract the trace context from the message
// payload and use it to start a *new* span as a child of the producer's
// span. The handler then runs inside that new context.
func (b *Bus) Subscribe(
	ctx context.Context,
	streamName, consumerName, subject string,
	handler HandlerFunc,
) (func(), error) {
	var stream jetstream.Stream
	var err error

	deadline := time.Now().Add(30 * time.Second)
	// Reuse one timer across iterations so we don't strand a fresh
	// timer per loop turn (each one stays live until it fires).
	retry := time.NewTimer(0)
	if !retry.Stop() {
		<-retry.C
	}
	defer retry.Stop()
	for {
		stream, err = b.js.Stream(ctx, streamName)
		if err == nil {
			break
		}
		if !errors.Is(err, jetstream.ErrStreamNotFound) {
			return nil, fmt.Errorf("get stream %s: %w", streamName, err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("stream %s did not appear within 30s", streamName)
		}
		retry.Reset(1 * time.Second)
		select {
		case <-ctx.Done():
			if !retry.Stop() {
				<-retry.C
			}
			return nil, ctx.Err()
		case <-retry.C:
		}
	}

	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       consumerName,
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    5,
		AckWait:       30 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("create consumer: %w", err)
	}

	tr := otel.Tracer(tracerName)
	consCtx, err := cons.Consume(func(msg jetstream.Msg) {
		carrier := ExtractCarrier(msg.Data())
		parentCtx := otel.GetTextMapPropagator().Extract(ctx, carrier)

		// Step 2: start the consumer span as a child of the producer span.
		msgCtx, span := tr.Start(parentCtx, "consume "+subject,
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				attribute.String("messaging.system", "nats"),
				attribute.String("messaging.destination.name", subject),
				attribute.String("messaging.consumer", consumerName),
			),
		)
		defer span.End()

		// Step 3: per-message timeout.
		msgCtx, cancel := context.WithTimeout(msgCtx, 25*time.Second)
		defer cancel()

		// Recover from a panicking handler so a single bad message
		// can't take down the consumer goroutine (silent death) — Nak
		// with backoff and let JetStream redeliver.
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("handler panic: %v", r)
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
				_ = msg.NakWithDelay(5 * time.Second)
			}
		}()

		if err := handler(msgCtx, msg.Data()); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			_ = msg.NakWithDelay(2 * time.Second)
			return
		}
		_ = msg.Ack()
	})
	if err != nil {
		return nil, fmt.Errorf("start consume: %w", err)
	}
	return consCtx.Stop, nil
}

