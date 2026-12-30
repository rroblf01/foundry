package redis

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Message is one Pub/Sub message.
type Message struct {
	Channel string
	Pattern string
	Payload []byte
}

// PubSub is a dedicated subscribed connection.
type PubSub struct {
	client    *Client
	conn      *redisConn
	closed    atomic.Bool
	closeOnce sync.Once
}

// Subscribe opens a dedicated connection and subscribes to channels. It returns
// once the server has confirmed every subscription, so messages published
// afterwards are delivered.
func (c *Client) Subscribe(ctx context.Context, channels ...string) (*PubSub, error) {
	if c == nil || c.closed.Load() {
		return nil, ErrClosed
	}
	if len(channels) == 0 {
		return nil, errors.New("redis: Subscribe needs at least one channel")
	}
	args := make([]any, 0, len(channels)+1)
	args = append(args, "SUBSCRIBE")
	for _, channel := range channels {
		if channel == "" {
			return nil, errors.New("redis: subscription channel is empty")
		}
		args = append(args, channel)
	}
	connection, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	subscription := &PubSub{client: c, conn: connection}
	var command []byte
	command, err = encodeCommand(args)
	if err == nil {
		err = connection.write(ctx, c.opts, command)
	}
	// Each channel is acknowledged separately.
	for i := 0; err == nil && i < len(channels); i++ {
		var reply any
		reply, err = connection.read(ctx, c.opts)
		if protocolError, ok := reply.(*Error); err == nil && ok {
			err = protocolError
		}
	}
	if err != nil {
		_ = connection.close()
		return nil, err
	}
	return subscription, nil
}

func encodeCommand(args []any) ([]byte, error) {
	var buffer bytes.Buffer
	if err := appendCommand(&buffer, args); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// Receive waits for the next message. It skips subscribe/unsubscribe
// acknowledgements and returns context cancellation when ctx ends.
func (ps *PubSub) Receive(ctx context.Context) (Message, error) {
	if ps == nil || ps.closed.Load() || ps.conn == nil {
		return Message{}, ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		value, err := ps.read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return Message{}, ctx.Err()
			}
			return Message{}, err
		}
		if protocolError, ok := value.(*Error); ok {
			return Message{}, protocolError
		}
		array, ok := value.([]any)
		if !ok || len(array) == 0 {
			return Message{}, errors.New("redis: unexpected Pub/Sub reply")
		}
		kind, err := textValue(array[0])
		if err != nil {
			return Message{}, err
		}
		switch kind {
		case "message":
			if len(array) < 3 {
				return Message{}, errors.New("redis: malformed Pub/Sub message")
			}
			channel, err := textValue(array[1])
			if err != nil {
				return Message{}, err
			}
			payload, err := bytesValue(array[2])
			if err != nil {
				return Message{}, err
			}
			return Message{Channel: channel, Payload: append([]byte(nil), payload...)}, nil
		case "pmessage":
			if len(array) < 4 {
				return Message{}, errors.New("redis: malformed Pub/Sub pattern message")
			}
			pattern, err := textValue(array[1])
			if err != nil {
				return Message{}, err
			}
			channel, err := textValue(array[2])
			if err != nil {
				return Message{}, err
			}
			payload, err := bytesValue(array[3])
			if err != nil {
				return Message{}, err
			}
			return Message{Pattern: pattern, Channel: channel, Payload: append([]byte(nil), payload...)}, nil
		case "subscribe", "unsubscribe", "psubscribe", "punsubscribe", "pong":
			continue
		default:
			return Message{}, errors.New("redis: unexpected Pub/Sub event " + kind)
		}
	}
}

func (ps *PubSub) read(ctx context.Context) (any, error) {
	if ps.closed.Load() {
		return nil, ErrClosed
	}
	var deadline time.Time
	if value, ok := ctx.Deadline(); ok {
		deadline = value
	}
	if err := ps.conn.nc.SetReadDeadline(deadline); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	var watcherDone chan struct{}
	if ctx.Done() != nil {
		watcherDone = make(chan struct{})
		go func() {
			defer close(watcherDone)
			select {
			case <-ctx.Done():
				_ = ps.conn.nc.SetReadDeadline(time.Now())
			case <-done:
			}
		}()
	}
	// Peek consumes nothing, so a cancelled wait leaves the stream intact.
	_, err := ps.conn.br.Peek(1)
	close(done)
	if watcherDone != nil {
		<-watcherDone
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var value any
	if err == nil {
		// A message has started to arrive: finish reading it.
		var limit time.Time
		if timeout := ps.client.opts.ReadTimeout; timeout > 0 {
			limit = time.Now().Add(timeout)
		}
		if err = ps.conn.nc.SetReadDeadline(limit); err == nil {
			value, err = readValue(ps.conn.br)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		ps.conn.broken = true
		return nil, err
	}
	return value, nil
}

// Close closes the dedicated subscription connection.
func (ps *PubSub) Close() error {
	if ps == nil {
		return nil
	}
	var err error
	ps.closeOnce.Do(func() {
		ps.closed.Store(true)
		if ps.conn != nil {
			err = ps.conn.close()
		}
	})
	return err
}
