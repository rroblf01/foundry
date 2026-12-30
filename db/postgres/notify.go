package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Notify sends a NOTIFY message on channel.
func (p *Pool) Notify(ctx context.Context, channel, payload string) error {
	if strings.TrimSpace(channel) == "" {
		return fmt.Errorf("postgres: NOTIFY channel is empty")
	}
	_, err := p.Exec(ctx, `SELECT pg_notify($1, $2)`, channel, payload)
	return err
}

// Listen subscribes to a channel on a dedicated connection. The handler runs
// for each notification until the returned cancel function is called or ctx is
// canceled. A lost connection is opened again; notifications sent in between
// are lost.
func (p *Pool) Listen(ctx context.Context, channel string, handler func(payload string)) (func(), error) {
	if strings.TrimSpace(channel) == "" {
		return nil, fmt.Errorf("postgres: LISTEN channel is empty")
	}
	if handler == nil {
		return nil, fmt.Errorf("postgres: LISTEN handler is nil")
	}
	c, err := p.listenConn(ctx, channel)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	go func() {
		for c != nil {
			// Closing the connection is what interrupts the blocking read.
			current := c
			closed := context.AfterFunc(ctx, func() { current.nc.Close() })
			for {
				messageType, body, err := current.readMessage()
				if err != nil {
					break
				}
				if messageType == msgNotification {
					if payload, ok := parseNotification(body); ok {
						handler(payload)
					}
				}
			}
			closed()
			current.close()
			<-p.slots
			c = p.relisten(ctx, channel)
		}
	}()
	return stop, nil
}

// listenConn takes a pool slot for a connection subscribed to channel.
func (p *Pool) listenConn(ctx context.Context, channel string) (*conn, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.query(ctx, "LISTEN "+quoteNotifyChannel(channel)); err != nil {
		c.close()
		<-p.slots
		return nil, err
	}
	return c, nil
}

// relisten retries with backoff until it succeeds, ctx ends or the pool is
// closed, in which cases it returns nil.
func (p *Pool) relisten(ctx context.Context, channel string) *conn {
	for delay := 100 * time.Millisecond; ; delay = min(delay*2, 5*time.Second) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		c, err := p.listenConn(ctx, channel)
		if err == nil {
			return c
		}
		if errors.Is(err, ErrClosed) {
			return nil
		}
	}
}

func quoteNotifyChannel(channel string) string {
	return `"` + strings.ReplaceAll(channel, `"`, `""`) + `"`
}

func parseNotification(body []byte) (string, bool) {
	if len(body) < 4 {
		return "", false
	}
	offset := 4
	_, next, err := readCString(body, offset)
	if err != nil {
		return "", false
	}
	payload, _, err := readCString(body, next)
	if err != nil {
		return "", false
	}
	return payload, true
}
