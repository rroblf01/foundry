package postgres

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"time"
)

const cancelRequestCode = 80877102

// Cancel asks the server to cancel the query running on the backend identified
// by pid and secret. It opens a short-lived cancellation connection.
func (p *Pool) Cancel(ctx context.Context, pid, secret uint32) error {
	dialer := net.Dialer{Timeout: p.cfg.ConnectTimeout}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(p.cfg.Host, fmt.Sprint(p.cfg.Port)))
	if err != nil {
		return fmt.Errorf("postgres: cancel connect: %w", err)
	}
	defer raw.Close()
	c := &conn{cfg: p.cfg, nc: raw}
	if err := c.negotiateTLS(ctx); err != nil {
		return err
	}
	defer c.nc.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.nc.SetDeadline(deadline)
	} else {
		_ = c.nc.SetDeadline(time.Now().Add(5 * time.Second))
	}
	var packet [16]byte
	binary.BigEndian.PutUint32(packet[0:4], 16)
	binary.BigEndian.PutUint32(packet[4:8], cancelRequestCode)
	binary.BigEndian.PutUint32(packet[8:12], pid)
	binary.BigEndian.PutUint32(packet[12:16], secret)
	if _, err := c.nc.Write(packet[:]); err != nil {
		return fmt.Errorf("postgres: cancel request: %w", err)
	}
	return nil
}
