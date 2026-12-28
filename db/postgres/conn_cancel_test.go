package postgres

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

type cancelTestConn struct {
	mu           sync.Mutex
	calls        int
	deadline     time.Time
	watcherInSet chan struct{}
	cleanupInSet chan struct{}
	release      chan struct{}
}

func newCancelTestConn() *cancelTestConn {
	return &cancelTestConn{
		watcherInSet: make(chan struct{}),
		cleanupInSet: make(chan struct{}),
		release:      make(chan struct{}),
	}
}

func (c *cancelTestConn) SetDeadline(deadline time.Time) error {
	c.mu.Lock()
	c.calls++
	call := c.calls
	c.deadline = deadline
	c.mu.Unlock()
	if call == 1 {
		close(c.watcherInSet)
		<-c.release
		c.mu.Lock()
		c.deadline = deadline
		c.mu.Unlock()
	} else if call == 2 {
		close(c.cleanupInSet)
	}
	return nil
}

func (c *cancelTestConn) currentDeadline() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deadline
}

func (c *cancelTestConn) Read([]byte) (int, error)         { return 0, net.ErrClosed }
func (c *cancelTestConn) Write(p []byte) (int, error)      { return len(p), nil }
func (c *cancelTestConn) Close() error                     { return nil }
func (c *cancelTestConn) LocalAddr() net.Addr              { return cancelTestAddr("local") }
func (c *cancelTestConn) RemoteAddr() net.Addr             { return cancelTestAddr("remote") }
func (c *cancelTestConn) SetReadDeadline(time.Time) error  { return nil }
func (c *cancelTestConn) SetWriteDeadline(time.Time) error { return nil }

type cancelTestAddr string

func (a cancelTestAddr) Network() string { return "test" }
func (a cancelTestAddr) String() string  { return string(a) }

func TestRunWaitsForCancelWatcherBeforeResettingDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	connection := newCancelTestConn()
	c := &conn{nc: connection}
	result := make(chan error, 1)
	go func() {
		result <- c.run(ctx, func() error {
			cancel()
			<-connection.watcherInSet
			return nil
		})
	}()
	select {
	case <-connection.cleanupInSet:
		close(connection.release)
		<-result
		time.Sleep(10 * time.Millisecond)
		if deadline := connection.currentDeadline(); !deadline.IsZero() {
			t.Fatalf("cancel watcher poisoned the connection deadline: %v", deadline)
		}
	case <-time.After(200 * time.Millisecond):
		// The correct path waits for the blocked watcher before resetting the
		// deadline, so release it now and verify the final state.
		close(connection.release)
		<-result
		if deadline := connection.currentDeadline(); !deadline.IsZero() {
			t.Fatalf("deadline was not cleared after run: %v", deadline)
		}
	}
}
