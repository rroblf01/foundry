package channels

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/redis"
)

// RedisBroker shares hub rooms across processes using Redis Pub/Sub.
// Messages are fire-and-forget; use another transport if durable delivery is
// required.
type RedisBroker struct {
	Client *redis.Client
	// Prefix namespaces Pub/Sub channel names. It defaults to
	// "foundry_channels".
	Prefix string
}

// NewRedisBroker returns a broker backed by client.
func NewRedisBroker(client *redis.Client) *RedisBroker {
	return &RedisBroker{Client: client}
}

func (b *RedisBroker) channelName(topic string) string {
	prefix := strings.TrimSpace(b.Prefix)
	if prefix == "" {
		prefix = "foundry_channels"
	}
	return prefix + ":" + topic
}

// Publish sends payload to every instance subscribed to topic.
func (b *RedisBroker) Publish(ctx context.Context, topic string, payload []byte) error {
	if b == nil || b.Client == nil {
		return errors.New("channels: RedisBroker needs a Client")
	}
	if strings.TrimSpace(topic) == "" {
		return errors.New("channels: broker topic is required")
	}
	_, err := b.Client.Do(ctx, "PUBLISH", b.channelName(topic), payload)
	return err
}

// Subscribe listens for broker messages until the returned cancel function is
// called or ctx is canceled. It subscribes again after losing the connection;
// messages published in between are lost.
func (b *RedisBroker) Subscribe(ctx context.Context, topic string, handler func(payload []byte)) (func(), error) {
	if b == nil || b.Client == nil {
		return nil, errors.New("channels: RedisBroker needs a Client")
	}
	if strings.TrimSpace(topic) == "" {
		return nil, errors.New("channels: broker topic is required")
	}
	if handler == nil {
		return nil, errors.New("channels: broker handler is nil")
	}
	name := b.channelName(topic)
	subscription, err := b.Client.Subscribe(ctx, name)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	go func() {
		for {
			message, err := subscription.Receive(ctx)
			if err == nil {
				handler(message.Payload)
				continue
			}
			_ = subscription.Close()
			if subscription = b.resubscribe(ctx, name); subscription == nil {
				return
			}
		}
	}()
	return stop, nil
}

// resubscribe retries with backoff until it succeeds, ctx ends or the client
// is closed, in which cases it returns nil.
func (b *RedisBroker) resubscribe(ctx context.Context, channel string) *redis.PubSub {
	for delay := 100 * time.Millisecond; ; delay = min(delay*2, 5*time.Second) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		subscription, err := b.Client.Subscribe(ctx, channel)
		if err == nil {
			return subscription
		}
		if errors.Is(err, redis.ErrClosed) {
			return nil
		}
	}
}
