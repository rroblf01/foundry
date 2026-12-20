package channels

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"time"
)

// Broker transports room messages between application instances. Publish and
// Subscribe address a topic; the Hub uses one topic per deployment. The
// payload is an opaque JSON envelope produced by Hub.
type Broker interface {
	Publish(ctx context.Context, topic string, payload []byte) error
	Subscribe(ctx context.Context, topic string, handler func(payload []byte)) (func(), error)
}

var (
	errNilHub    = errors.New("channels: nil hub")
	errNilBroker = errors.New("channels: nil broker")
	originSeq    atomic.Uint64
)

func newOriginID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return "hub-" + time.Now().UTC().Format("20060102150405") + "-" + hex.EncodeToString([]byte{
		byte(originSeq.Add(1)), byte(originSeq.Add(1) >> 8),
	})
}
