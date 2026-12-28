package middleware

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/web"
)

// SecurityOptions configures Security. Its zero value applies conservative
// defaults: nosniff, X-Frame-Options DENY and Referrer-Policy same-origin.
type SecurityOptions struct {
	// HSTSSeconds enables Strict-Transport-Security when greater than zero.
	HSTSSeconds int
	// HSTSIncludeSubdomains and HSTSPreload add their HSTS directives.
	HSTSIncludeSubdomains bool
	HSTSPreload           bool

	// SSLRedirect redirects non-secure requests to https.
	SSLRedirect bool
	// SSLRedirectStatus defaults to 301.
	SSLRedirectStatus int
	// SSLRedirectExempt lists URL path prefixes that never redirect.
	SSLRedirectExempt []string

	// ContentTypeNosniff defaults to true. Set DisableContentTypeNosniff to
	// suppress the header.
	ContentTypeNosniff        bool
	DisableContentTypeNosniff bool

	// XFrameOptions defaults to DENY. Use "-" to omit the header.
	XFrameOptions string
	// ReferrerPolicy defaults to same-origin. Use "-" to omit it.
	ReferrerPolicy string
	// ContentSecurityPolicy is optional.
	ContentSecurityPolicy string
}

// Security adds security headers, optional HSTS and SSL redirects.
type Security struct {
	HSTSSeconds           int
	HSTSIncludeSubdomains bool
	HSTSPreload           bool

	SSLRedirect       bool
	SSLRedirectStatus int
	SSLRedirectExempt []string

	ContentTypeNosniff        bool
	DisableContentTypeNosniff bool
	XFrameOptions             string
	ReferrerPolicy            string
	ContentSecurityPolicy     string
}

// SecurityMiddleware is an alias for Security.
type SecurityMiddleware = Security

// NewSecurity builds middleware from options.
func NewSecurity(options SecurityOptions) Security {
	return Security{
		HSTSSeconds:               options.HSTSSeconds,
		HSTSIncludeSubdomains:     options.HSTSIncludeSubdomains,
		HSTSPreload:               options.HSTSPreload,
		SSLRedirect:               options.SSLRedirect,
		SSLRedirectStatus:         options.SSLRedirectStatus,
		SSLRedirectExempt:         append([]string(nil), options.SSLRedirectExempt...),
		ContentTypeNosniff:        options.ContentTypeNosniff,
		DisableContentTypeNosniff: options.DisableContentTypeNosniff,
		XFrameOptions:             options.XFrameOptions,
		ReferrerPolicy:            options.ReferrerPolicy,
		ContentSecurityPolicy:     options.ContentSecurityPolicy,
	}
}

// SecurityFromSettings builds Security from the active settings.
func SecurityFromSettings() Security {
	settings, ok := conf.Lookup()
	if !ok {
		return Security{}
	}
	return Security{
		HSTSSeconds:           settings.SecurityHSTSSeconds,
		HSTSIncludeSubdomains: settings.SecurityHSTSIncludeSubdomains,
		HSTSPreload:           settings.SecurityHSTSPreload,
		SSLRedirect:           settings.SecuritySSLRedirect,
		SSLRedirectStatus:     settings.SecuritySSLRedirectStatus,
		SSLRedirectExempt:     append([]string(nil), settings.SecuritySSLRedirectExempt...),
		XFrameOptions:         settings.SecurityXFrameOptions,
		ReferrerPolicy:        settings.SecurityReferrerPolicy,
		ContentSecurityPolicy: settings.SecurityContentSecurityPolicy,
	}
}

// Process implements conf.Middleware.
func (s Security) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secure := isSecureRequest(r)
		if s.SSLRedirect && !secure && !s.exempt(r.URL.Path) {
			status := s.SSLRedirectStatus
			if status < 300 || status > 399 {
				status = http.StatusMovedPermanently
			}
			target := "https://" + r.Host + r.URL.RequestURI()
			http.Redirect(w, r, target, status)
			return
		}
		if !s.DisableContentTypeNosniff {
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		frame := s.XFrameOptions
		if frame == "" {
			frame = "DENY"
		}
		if frame != "-" {
			w.Header().Set("X-Frame-Options", frame)
		}
		referrer := s.ReferrerPolicy
		if referrer == "" {
			referrer = "same-origin"
		}
		if referrer != "-" {
			w.Header().Set("Referrer-Policy", referrer)
		}
		if s.ContentSecurityPolicy != "" {
			policy := s.ContentSecurityPolicy
			if strings.Contains(policy, "{{nonce}}") || strings.Contains(policy, "$NONCE") {
				nonce := newCSPNonce()
				policy = strings.ReplaceAll(policy, "{{nonce}}", nonce)
				policy = strings.ReplaceAll(policy, "$NONCE", nonce)
				state, request := web.EnsureState(r)
				state.Set(cspNonceContextKey{}, nonce)
				r = request
			}
			w.Header().Set("Content-Security-Policy", policy)
		}
		if secure && s.HSTSSeconds > 0 {
			value := "max-age=" + strconv.Itoa(s.HSTSSeconds)
			if s.HSTSIncludeSubdomains {
				value += "; includeSubDomains"
			}
			if s.HSTSPreload {
				value += "; preload"
			}
			w.Header().Set("Strict-Transport-Security", value)
		}
		next.ServeHTTP(w, r)
	})
}

func (s Security) exempt(path string) bool {
	for _, prefix := range s.SSLRedirectExempt {
		if prefix != "" && strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	for _, value := range strings.Split(r.Header.Get("X-Forwarded-Proto"), ",") {
		if strings.EqualFold(strings.TrimSpace(value), "https") {
			return true
		}
	}
	return false
}

var (
	_ conf.Middleware = Security{}
)

type cspNonceContextKey struct{}

// CSPNonce returns the per-request Content-Security-Policy nonce, or an empty
// string when the configured policy has no nonce placeholder.
func CSPNonce(r *http.Request) string {
	if state := web.State(r); state != nil {
		if raw, ok := state.Get(cspNonceContextKey{}); ok {
			if nonce, ok := raw.(string); ok {
				return nonce
			}
		}
	}
	nonce, _ := r.Context().Value(cspNonceContextKey{}).(string)
	return nonce
}

func newCSPNonce() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return base64.RawURLEncoding.EncodeToString(raw[:])
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}
