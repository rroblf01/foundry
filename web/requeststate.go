package web

import (
	"context"
	"net/http"
	"sync"
)

// RequestState is a single mutable per-request value stored once in the
// request context. Middleware can set session, messages, user, CSRF or request
// ID state without chaining r.WithContext/context.WithValue calls.
type RequestState struct {
	mu     sync.RWMutex
	values map[any]any
}

// Get returns a value stored in the request state.
func (s *RequestState) Get(key any) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	value, ok := s.values[key]
	s.mu.RUnlock()
	return value, ok
}

// Set stores a value in the request state.
func (s *RequestState) Set(key, value any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.values == nil {
		s.values = make(map[any]any)
	}
	s.values[key] = value
	s.mu.Unlock()
}

// Delete removes a value from the request state.
func (s *RequestState) Delete(key any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.values, key)
	s.mu.Unlock()
}

type requestStateKey struct{}

// State returns the RequestState attached to r, if any.
func State(r *http.Request) *RequestState {
	if r == nil {
		return nil
	}
	return StateFromContext(r.Context())
}

// StateFromContext returns the RequestState stored in ctx, if any.
func StateFromContext(ctx context.Context) *RequestState {
	if ctx == nil {
		return nil
	}
	state, _ := ctx.Value(requestStateKey{}).(*RequestState)
	return state
}

// EnsureState returns the request state and a request carrying it. When the
// state already exists, the original request is returned without cloning.
func EnsureState(r *http.Request) (*RequestState, *http.Request) {
	if state := State(r); state != nil {
		return state, r
	}
	state := &RequestState{}
	return state, r.WithContext(context.WithValue(r.Context(), requestStateKey{}, state))
}

// WithRequestState wraps next so every request starts with one RequestState.
func WithRequestState(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if State(r) == nil {
			state := &RequestState{}
			r = r.WithContext(context.WithValue(r.Context(), requestStateKey{}, state))
		}
		next.ServeHTTP(w, r)
	})
}

type drainContextKey struct{}

// WithDrainChannel attaches a channel that closes when the server drains. It is
// used by production serve and by streaming handlers to end cleanly.
func WithDrainChannel(ctx context.Context, done <-chan struct{}) context.Context {
	if done == nil {
		return ctx
	}
	return context.WithValue(ctx, drainContextKey{}, done)
}

// DrainDone returns the server drain channel from ctx, or nil when the server
// is not using drain signalling. A nil channel blocks forever in select.
func DrainDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	done, _ := ctx.Value(drainContextKey{}).(<-chan struct{})
	return done
}
