package middleware

import (
	"context"
	"net/http"
)

// Tracing starts a span or trace for every request and finishes it with the
// response status. The hook can adapt Foundry to any tracing backend.
type Tracing struct {
	Start func(ctx context.Context, r *http.Request) (context.Context, func(status int))
	Skip  func(*http.Request) bool
}

func (m Tracing) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.Start == nil {
			next.ServeHTTP(w, r)
			return
		}
		if m.Skip != nil && m.Skip(r) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, finish := m.Start(r.Context(), r)
		writer := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(writer, r.WithContext(ctx))
		if finish != nil {
			finish(writer.status)
		}
	})
}
