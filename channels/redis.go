package channels

import (
	"context"
	"errors"
	"strings"
	"sync"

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
// called or ctx is canceled.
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
	subscription, err := b.Client.Subscribe(ctx, b.channelName(topic))
	if err != nil {
		return nil, err
	}
	var once sync.Once
	cancel := func() {
		once.Do(func() { _ = subscription.Close() })
	}
	go func() {
		defer subscription.Close()
		for {
			message, err := subscription.Receive(ctx)
			if err != nil {
				return
			}
			handler(message.Payload)
		}
	}()
	return cancel, nil
}
