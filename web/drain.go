package web

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
)

// Drain coordinates graceful server shutdown with streaming handlers. Start
// closes Done and runs registered hooks once; SSE and WebSocket handlers can
// watch Done via DrainDone on the request context and exit promptly.
type Drain struct {
	draining atomic.Bool
	done     chan struct{}
	once     sync.Once

	hooksMu sync.Mutex
	hooks   []func()
}

// NewDrain returns a drain controller in the running state.
func NewDrain() *Drain {
	return &Drain{done: make(chan struct{})}
}

// Start marks the server as draining, closes Done and invokes registered
// hooks. Repeated calls are safe and have no effect.
func (d *Drain) Start() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		d.draining.Store(true)
		close(d.done)
		d.hooksMu.Lock()
		hooks := append([]func(){}, d.hooks...)
		d.hooks = nil
		d.hooksMu.Unlock()
		for _, hook := range hooks {
			hook()
		}
	})
}

// Draining reports whether Start has been called.
func (d *Drain) Draining() bool {
	return d != nil && d.draining.Load()
}

// Done returns a channel closed when draining starts. A nil Drain returns a
// channel that never closes.
func (d *Drain) Done() <-chan struct{} {
	if d == nil {
		return nil
	}
	return d.done
}

// OnStart registers a hook executed once when draining begins. If the drain
// has already started, hook runs immediately.
func (d *Drain) OnStart(hook func()) {
	if d == nil || hook == nil {
		return
	}
	if d.draining.Load() {
		hook()
		return
	}
	d.hooksMu.Lock()
	if d.draining.Load() {
		d.hooksMu.Unlock()
		hook()
		return
	}
	d.hooks = append(d.hooks, hook)
	d.hooksMu.Unlock()
}

// WithContext attaches the drain channel to ctx for streaming handlers.
func (d *Drain) WithContext(ctx context.Context) context.Context {
	if d == nil {
		return ctx
	}
	return WithDrainChannel(ctx, d.done)
}

// Middleware attaches the drain channel to every request context so streaming
// handlers can end cleanly during shutdown.
func (d *Drain) Middleware(next http.Handler) http.Handler {
	if d == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(d.WithContext(r.Context())))
	})
}
