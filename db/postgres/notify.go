package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
// canceled.
func (p *Pool) Listen(ctx context.Context, channel string, handler func(payload string)) (func(), error) {
	if strings.TrimSpace(channel) == "" {
		return nil, fmt.Errorf("postgres: LISTEN channel is empty")
	}
	if handler == nil {
		return nil, fmt.Errorf("postgres: LISTEN handler is nil")
	}
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.query(ctx, "LISTEN "+quoteNotifyChannel(channel)); err != nil {
		c.close()
		<-p.slots
		return nil, err
	}
	var once sync.Once
	done := make(chan struct{})
	cancel := func() {
		once.Do(func() {
			close(done)
			c.close()
			select {
			case <-p.slots:
			default:
			}
		})
	}
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-done:
		}
	}()
	go func() {
		for {
			messageType, body, err := c.readMessage()
			if err != nil {
				return
			}
			switch messageType {
			case msgNotification:
				payload, ok := parseNotification(body)
				if ok {
					handler(payload)
				}
			case msgErrorResponse:
				_ = parseErrorResponse(body)
			}
		}
	}()
	return cancel, nil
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
