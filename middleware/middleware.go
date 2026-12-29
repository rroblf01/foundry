// Package middleware bundles Foundry's built-in middleware.
package middleware

import (
	"net/http"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/messages"
	"github.com/rroblf01/foundry/v3/sessions"
)

// CSRF verifies CSRF tokens on unsafe requests. Exempt optionally identifies
// requests (for example stateless bearer-token API routes) that skip the token
// check.
type CSRF struct {
	Exempt func(*http.Request) bool
}

// Process implements conf.Middleware.
func (c CSRF) Process(next http.Handler) http.Handler {
	if settings, ok := conf.Lookup(); ok {
		csrf.SetSecure(settings.CSRFCookieSecure)
		csrf.SetTrustedOrigins(settings.CSRFTrustedOrigins)
	}
	return csrf.ProtectWithExempt(next, c.Exempt)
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

var (
	_ conf.Middleware = CSRF{}
	_ conf.Middleware = Session{}
	_ conf.Middleware = Messages{}
	_ conf.Middleware = Authentication{}
)
