// Package middleware bundles Foundry's built-in middleware.
package middleware

import (
	"net/http"

	"github.com/rroblf01/foundry/conf"
	"github.com/rroblf01/foundry/contrib/auth"
	"github.com/rroblf01/foundry/csrf"
	"github.com/rroblf01/foundry/messages"
	"github.com/rroblf01/foundry/sessions"
)

// CSRF verifies CSRF tokens on unsafe requests.
type CSRF struct{}

// Process implements conf.Middleware.
func (CSRF) Process(next http.Handler) http.Handler {
	return csrf.Protect(next)
}

// Session loads and saves the session around each request.
type Session struct {
	Manager *sessions.Manager
}

// Process implements conf.Middleware.
func (s Session) Process(next http.Handler) http.Handler {
	if s.Manager == nil {
		return next
	}
	return s.Manager.Middleware(next)
}

// Messages moves flash messages between the session and the request.
type Messages struct{}

// Process implements conf.Middleware.
func (Messages) Process(next http.Handler) http.Handler {
	return messages.Middleware(next)
}

// Authentication attaches the logged-in user to the request.
type Authentication struct{}

// Process implements conf.Middleware.
func (Authentication) Process(next http.Handler) http.Handler {
	return auth.Middleware(next)
}

// Security adds conservative security headers.
type Security struct{}

// Process implements conf.Middleware.
func (Security) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

var (
	_ conf.Middleware = CSRF{}
	_ conf.Middleware = Session{}
	_ conf.Middleware = Messages{}
	_ conf.Middleware = Security{}
	_ conf.Middleware = Authentication{}
)
