package events

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Bus wraps a NATS connection + JetStream context.
type Bus struct {
	nc *nats.Conn
	js jetstream.JetStream
}

// Connect opens a NATS connection and initialises JetStream.
// Caller must call Close() on shutdown.
func Connect(ctx context.Context, url string) (*Bus, error) {
	nc, err := nats.Connect(url,
		nats.MaxReconnects(-1),                // reconnect forever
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

func (b *Bus) Close() {
	b.nc.Close()
}

func (b *Bus) JS() jetstream.JetStream { return b.js }

// EnsureStream creates a JetStream stream if it does not exist.
// Idempotent — safe to call on every startup.
func (b *Bus) EnsureStream(ctx context.Context, name string, subjects []string) error {
	_, err := b.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      name,
		Subjects:  subjects,
		Retention: jetstream.LimitsPolicy,            // delete by age/size, not after consumption
		MaxAge:    7 * 24 * time.Hour,                // keep 7 days
		Storage:   jetstream.FileStorage,
	})
	if err != nil {
		return fmt.Errorf("ensure stream %s: %w", name, err)
	}
	return nil
}

// Publish marshals payload to JSON and publishes to subject. The publish
// is synchronous — by the time it returns without error, JetStream has
// durably persisted the message.
func (b *Bus) Publish(ctx context.Context, subject string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if _, err := b.js.Publish(ctx, subject, body); err != nil {
		return fmt.Errorf("publish %s: %w", subject, err)
	}
	return nil
}

// HandlerFunc is what callers pass to Subscribe. Returning an error
// causes the message to be NAK'd and redelivered after a backoff.
type HandlerFunc func(ctx context.Context, data []byte) error

// Subscribe creates (or reuses) a durable consumer named `consumerName`
// on `streamName`, filtered to `subject`, and runs `handler` for each
// message.
//
// The returned cleanup func should be called on shutdown — it stops
// consumption gracefully.
func (b *Bus) Subscribe(
	ctx context.Context,
	streamName, consumerName, subject string,
	handler HandlerFunc,
) (func(), error) {
	stream, err := b.js.Stream(ctx, streamName)
	if err != nil {
		return nil, fmt.Errorf("get stream %s: %w", streamName, err)
	}
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       consumerName,
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    5,                       // retry up to 5 times before parking
		AckWait:       30 * time.Second,        // re-deliver if not ack'd in 30s
	})
	if err != nil {
		return nil, fmt.Errorf("create consumer: %w", err)
	}

	consCtx, err := cons.Consume(func(msg jetstream.Msg) {
		// Each message gets its own context derived from the parent.
		// We use the parent ctx for cancellation but a fresh deadline
		// per message so a slow handler doesn't poison the consumer.
		msgCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()

		if err := handler(msgCtx, msg.Data()); err != nil {
			// Handler failed — NAK with delay. JetStream will redeliver.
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
