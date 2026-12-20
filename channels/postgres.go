package channels

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db/postgres"
)

// PostgresBroker shares hub rooms across processes using PostgreSQL
// LISTEN/NOTIFY. Messages are base64 encoded inside the notification payload,
// which PostgreSQL limits to 8000 bytes.
type PostgresBroker struct {
	Pool *postgres.Pool
	// Prefix namespaces channel names. It defaults to "foundry_channels".
	Prefix string
}

// NewPostgresBroker returns a broker backed by a PostgreSQL pool.
func NewPostgresBroker(pool *postgres.Pool) *PostgresBroker {
	return &PostgresBroker{Pool: pool}
}

// NotifyPayloadLimit is the maximum encoded payload accepted by Publish.
const NotifyPayloadLimit = 7900

func (b *PostgresBroker) channelName(topic string) string {
	prefix := b.Prefix
	if prefix == "" {
		prefix = "foundry_channels"
	}
	var cleaned strings.Builder
	for _, r := range prefix {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			cleaned.WriteRune(r)
		} else {
			cleaned.WriteByte('_')
		}
	}
	sum := sha256.Sum256([]byte(topic))
	return fmt.Sprintf("%s_%x", cleaned.String(), sum[:8])
}

// Publish sends payload to every listening instance.
func (b *PostgresBroker) Publish(ctx context.Context, topic string, payload []byte) error {
	if b == nil || b.Pool == nil {
		return errors.New("channels: PostgresBroker needs a Pool")
	}
	if topic == "" {
		return errors.New("channels: broker topic is required")
	}
	encoded := base64.RawStdEncoding.EncodeToString(payload)
	if len(encoded) > NotifyPayloadLimit {
		return fmt.Errorf("channels: broker payload of %d bytes exceeds PostgreSQL NOTIFY limit", len(payload))
	}
	return b.Pool.Notify(ctx, b.channelName(topic), encoded)
}

// Subscribe listens for broker messages until the returned cancel function is
// called or ctx is canceled.
func (b *PostgresBroker) Subscribe(ctx context.Context, topic string, handler func(payload []byte)) (func(), error) {
	if b == nil || b.Pool == nil {
		return nil, errors.New("channels: PostgresBroker needs a Pool")
	}
	if topic == "" {
		return nil, errors.New("channels: broker topic is required")
	}
	if handler == nil {
		return nil, errors.New("channels: broker handler is nil")
	}
	return b.Pool.Listen(ctx, b.channelName(topic), func(encoded string) {
		payload, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			return
		}
		handler(payload)
	})
}
