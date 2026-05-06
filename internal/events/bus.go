package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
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
// We use reflection to set the TraceCarrier field. If a value is passed, we
// take a copy so we don't mutate the caller's variable.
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

	// Inject the *current* trace context into the envelope before marshalling.
	// If payload is a value (not a pointer), we make a settable copy.
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)

	settable, err := makeSettable(payload)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	if err := setTraceCarrier(settable, carrier); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	body, err := json.Marshal(settable)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("marshal: %w", err)
	}

	if _, err := b.js.Publish(ctx, subject, body); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("publish %s: %w", subject, err)
	}
	return nil
}

// makeSettable returns a pointer to a value we can mutate via reflection.
// If payload is already a pointer to a struct, it's returned as-is.
// If payload is a struct value, we allocate a new pointer and copy into it.
func makeSettable(payload any) (any, error) {
	v := reflect.ValueOf(payload)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil, fmt.Errorf("payload is nil pointer")
		}
		return payload, nil
	}
	if v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("payload must be a struct or *struct, got %T", payload)
	}
	// Allocate a new pointer of the same type and copy the struct in.
	p := reflect.New(v.Type())
	p.Elem().Set(v)
	return p.Interface(), nil
}

// setTraceCarrier uses reflection to set the TraceCarrier field on
// any pointer to a struct that embeds EventEnvelope.
func setTraceCarrier(payload any, carrier map[string]string) error {
	v := reflect.ValueOf(payload)
	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("payload must be a pointer to a struct embedding EventEnvelope, got %T", payload)
	}
	v = v.Elem()
	envField := v.FieldByName("EventEnvelope")
	if !envField.IsValid() {
		return fmt.Errorf("payload %T does not embed EventEnvelope", payload)
	}
	tcField := envField.FieldByName("TraceCarrier")
	if !tcField.IsValid() || !tcField.CanSet() {
		return fmt.Errorf("payload %T does not have a settable TraceCarrier field", payload)
	}
	tcField.Set(reflect.ValueOf(carrier))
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
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(1 * time.Second):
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
		// Step 1: try to extract trace context from the message body.
		// (The body is JSON; we peek at the trace_carrier field without
		// unmarshalling the whole thing.)
		carrier := extractCarrier(msg.Data())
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

// extractCarrier pulls the trace_carrier map out of a JSON-encoded
// event envelope without doing a full unmarshal of the whole payload.
// Returns an empty MapCarrier if the field is missing — that's fine,
// the consumer span will just be a new root.
func extractCarrier(body []byte) propagation.MapCarrier {
	// We unmarshal into a minimal struct that only knows about TraceCarrier.
	// This works regardless of the concrete event type.
	var probe struct {
		TraceCarrier map[string]string `json:"trace_carrier"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.TraceCarrier == nil {
		return propagation.MapCarrier{}
	}
	return probe.TraceCarrier
}
