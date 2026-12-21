// Package csrf implements cross-site request forgery protection using the
// double-submit cookie pattern.
package csrf

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Cookie and header names used by the middleware.
const (
	CookieName = "csrftoken"
	HeaderName = "X-CSRFToken"
	FormField  = "csrfmiddlewaretoken"
)

type contextKey struct{}

var tokenKey contextKey

var secureCookies bool

// SetSecure forces the Secure attribute on CSRF cookies regardless of the
// request transport. It is normally set from Settings.CSRFCookieSecure.
func SetSecure(secure bool) { secureCookies = secure }

func secureRequest(r *http.Request) bool {
	return secureCookies || r.TLS != nil
}

// Generate returns a fresh CSRF token.
func Generate() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// TokenFromCookie returns the token stored in the request cookie.
func TokenFromCookie(r *http.Request) string {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// Token returns the token attached to the request by the middleware, or the
// cookie value when the middleware is not active.
func Token(r *http.Request) string {
	if value, ok := r.Context().Value(tokenKey).(string); ok && value != "" {
		return value
	}
	return TokenFromCookie(r)
}

// SetCookie writes the CSRF cookie.
func SetCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((365 * 24 * time.Hour).Seconds()),
	})
}

// Protect wraps a handler with CSRF verification.
func Protect(next http.Handler) http.Handler {
	return ProtectWithExempt(next, nil)
}

// ProtectWithExempt wraps a handler with CSRF verification, skipping the token
// check for unsafe requests accepted by exempt. Exempt paths should rely on
// stateless authentication such as bearer tokens rather than cookies.
func ProtectWithExempt(next http.Handler, exempt func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := TokenFromCookie(r)
		if token == "" {
			generated, err := Generate()
			if err != nil {
				http.Error(w, "csrf: cannot generate a token", http.StatusInternalServerError)
				return
			}
			token = generated
			SetCookie(w, token, secureRequest(r))
		}
		request := r.WithContext(context.WithValue(r.Context(), tokenKey, token))

		if isSafeMethod(request.Method) || (exempt != nil && exempt(request)) {
			next.ServeHTTP(w, request)
			return
		}
		submitted := request.Header.Get(HeaderName)
		if submitted == "" {
			var parseErr error
			if strings.HasPrefix(strings.ToLower(request.Header.Get("Content-Type")), "multipart/form-data") {
				parseErr = request.ParseMultipartForm(1 << 20)
			} else {
				parseErr = request.ParseForm()
			}
			if parseErr != nil {
				var maxBytes *http.MaxBytesError
				if errors.As(parseErr, &maxBytes) {
					http.Error(w, "Request body is too large.", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "Malformed form body.", http.StatusBadRequest)
				return
			}
			submitted = request.PostFormValue(FormField)
		}
		if submitted == "" || subtle.ConstantTimeCompare([]byte(submitted), []byte(token)) != 1 {
			http.Error(w, "CSRF verification failed. Request aborted.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, request)
	})
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}
