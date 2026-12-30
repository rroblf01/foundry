// Package web is Foundry's HTTP layer: requests, responses, URL routing and
// static file serving on top of net/http.
package web

import (
	"fmt"
	"net/http"
	"strconv"
)

// Request is an HTTP request with the parameters captured by the router.
type Request struct {
	*http.Request

	// Params holds the path parameters extracted from the URL pattern.
	Params map[string]string

	// URLName is the name of the matched route, with its namespace, like
	// request.resolver_match.view_name. It is empty for unnamed routes.
	URLName string
}

// Param returns a path parameter.
func (r *Request) Param(name string) string {
	return r.Params[name]
}

// ParamInt returns a path parameter parsed as int64.
func (r *Request) ParamInt(name string) (int64, error) {
	value, ok := r.Params[name]
	if !ok {
		return 0, fmt.Errorf("web: missing path parameter %q", name)
	}
	return strconv.ParseInt(value, 10, 64)
}

// ParamIntDefault returns the parameter or fallback when missing or invalid.
func (r *Request) ParamIntDefault(name string, fallback int64) int64 {
	value, err := r.ParamInt(name)
	if err != nil {
		return fallback
	}
	return value
}

// Handler is the signature of a Foundry view.
type Handler func(http.ResponseWriter, *Request)

// Adapt converts a standard http.Handler into a Foundry Handler.
func Adapt(handler http.Handler) Handler {
	return func(w http.ResponseWriter, r *Request) {
		handler.ServeHTTP(w, r.Request)
	}
}

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler
