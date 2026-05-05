package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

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

func (b *Bus) Close() { b.nc.Close() }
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

type HandlerFunc func(ctx context.Context, data []byte) error

// Subscribe creates (or reuses) a durable consumer. Retries briefly
// if the stream does not yet exist — useful when consumer service
// starts up faster than the producer that owns the stream.
func (b *Bus) Subscribe(
	ctx context.Context,
	streamName, consumerName, subject string,
	handler HandlerFunc,
) (func(), error) {
	var stream jetstream.Stream
	var err error

	// Wait up to 30s for the stream to exist.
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

	consCtx, err := cons.Consume(func(msg jetstream.Msg) {
		msgCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()

		if err := handler(msgCtx, msg.Data()); err != nil {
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
