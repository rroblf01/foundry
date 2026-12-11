package web

import (
	"context"
	"net/http"
	"strings"
)

type streamingContextKey struct{}

// WithStreaming marks a request as streaming so buffering middleware passes
// writes and flushes through to the underlying ResponseWriter.
func WithStreaming(ctx context.Context) context.Context {
	return context.WithValue(ctx, streamingContextKey{}, true)
}

// IsStreamingRequest reports whether a request is marked for streaming or
// negotiates Server-Sent Events.
func IsStreamingRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if streaming, ok := r.Context().Value(streamingContextKey{}).(bool); ok && streaming {
		return true
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream") {
		return true
	}
	if r.Header.Get("Upgrade") != "" || strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") {
		return true
	}
	return false
}
