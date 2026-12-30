package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"
)

// ErrorHook observes a server error. It runs on the request goroutine, so slow
// work belongs in the background.
type ErrorHook func(r *http.Request, err error, stack []byte)

var errorHooks struct {
	sync.RWMutex
	list []*ErrorHook
}

// OnServerError adds a hook for every reported server error, like a handler on
// Django's django.request logger. The returned function removes it.
func OnServerError(hook ErrorHook) (remove func()) {
	entry := &hook
	errorHooks.Lock()
	errorHooks.list = append(errorHooks.list, entry)
	errorHooks.Unlock()
	return func() {
		errorHooks.Lock()
		defer errorHooks.Unlock()
		errorHooks.list = slices.DeleteFunc(slices.Clone(errorHooks.list), func(item *ErrorHook) bool { return item == entry })
	}
}

// ReportServerError logs a server error with slog and runs the OnServerError
// hooks. ServerError and the panic recovery call it. r may be nil.
func ReportServerError(r *http.Request, err error) {
	if err == nil {
		err = errors.New("unknown server error")
	}
	// A client that went away is not a fault of the server.
	if errors.Is(err, context.Canceled) {
		slog.Debug("request canceled", "error", err)
		return
	}
	stack := debug.Stack()
	attributes := []any{"error", err}
	if r != nil && r.URL != nil {
		// The query string is left out: it may carry tokens.
		attributes = append(attributes, "method", r.Method, "path", r.URL.Path)
	}
	slog.Error("server error", attributes...)
	errorHooks.RLock()
	hooks := errorHooks.list
	errorHooks.RUnlock()
	for _, hook := range hooks {
		func() {
			// A broken hook must not take the error response down with it.
			defer func() {
				if recovered := recover(); recovered != nil {
					slog.Error("server error hook panicked", "panic", recovered)
				}
			}()
			(*hook)(r, err, stack)
		}()
	}
}

func rawRequest(r *Request) *http.Request {
	if r == nil {
		return nil
	}
	return r.Request
}
