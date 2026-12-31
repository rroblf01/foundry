// Package csrf implements cross-site request forgery protection using the
// double-submit cookie pattern.
package csrf

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// Cookie and header names used by the middleware.
const (
	CookieName = "csrftoken"
	HeaderName = "X-CSRFToken"
	FormField  = "csrfmiddlewaretoken"

	// TokenRequestHeader asks the middleware to materialize and set the CSRF
	// cookie on an otherwise safe request. It is used by test clients and
	// token bootstrap endpoints.
	TokenRequestHeader = "X-Foundry-CSRF-Request"
)

type contextKey struct{}

var tokenKey contextKey
var providerKey contextKey

var secureCookies bool

// SetSecure forces the Secure attribute on CSRF cookies regardless of the
// request transport. It is normally set from Settings.CSRFCookieSecure.
func SetSecure(secure bool) { secureCookies = secure }

func secureRequest(r *http.Request) bool {
	return secureCookies || r.TLS != nil
}

var trustedOrigins atomic.Pointer[[]string]

// SetTrustedOrigins lists additional origins allowed to send unsafe requests,
// such as "https://app.example.com" or "https://*.example.com". It is normally
// set from Settings.CSRFTrustedOrigins.
func SetTrustedOrigins(origins []string) {
	list := make([]string, 0, len(origins))
	for _, origin := range origins {
		list = append(list, strings.ToLower(strings.TrimSuffix(origin, "/")))
	}
	trustedOrigins.Store(&list)
}

// originAllowed validates the Origin header of an unsafe request, as Django
// does. Requests without the header rely on the token alone.
func originAllowed(r *http.Request) bool {
	origin := strings.ToLower(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	scheme, host, ok := strings.Cut(origin, "://")
	if !ok {
		return false // includes the opaque origin "null"
	}
	// A TLS request must not be driven by a plain HTTP page. The reverse is
	// accepted because a proxy may terminate TLS in front of the server.
	if strings.EqualFold(host, r.Host) && (scheme == "https" || (scheme == "http" && r.TLS == nil)) {
		return true
	}
	list := trustedOrigins.Load()
	if list == nil {
		return false
	}
	for _, trusted := range *list {
		if trusted == origin {
			return true
		}
		prefix, suffix, wildcard := strings.Cut(trusted, "*")
		if wildcard && prefix == scheme+"://" && strings.HasPrefix(suffix, ".") && strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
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

// tokenProvider lazily materialises a CSRF token on first use. Existing
// cookies are reused without reissuing Set-Cookie.
type tokenProvider struct {
	mu           sync.Mutex
	token        string
	generated    bool
	materialized bool
}

func newTokenProvider(r *http.Request) *tokenProvider {
	return &tokenProvider{token: TokenFromCookie(r)}
}

func (p *tokenProvider) Token() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.materialized {
		return p.token
	}
	p.materialized = true
	if p.token != "" {
		return p.token
	}
	if generated, err := Generate(); err == nil {
		p.token = generated
		p.generated = true
	}
	return p.token
}

func (p *tokenProvider) CookieToken() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.materialized || !p.generated || p.token == "" {
		return "", false
	}
	return p.token, true
}

// Token returns the token attached to the request by the middleware, or the
// cookie value when the middleware is not active. On safe requests without a
// cookie, calling Token materialises a new token and cookie lazily.
func Token(r *http.Request) string {
	if state := web.State(r); state != nil {
		if raw, ok := state.Get(providerKey); ok {
			if provider, ok := raw.(*tokenProvider); ok && provider != nil {
				return provider.Token()
			}
		}
	}
	if provider, ok := r.Context().Value(providerKey).(*tokenProvider); ok && provider != nil {
		return provider.Token()
	}
	if value, ok := r.Context().Value(tokenKey).(string); ok && value != "" {
		return value
	}
	return TokenFromCookie(r)
}

// Used reports whether the response to r carries the visitor's token, which
// makes it personal: page caches must not store it.
func Used(r *http.Request) bool {
	state := web.State(r)
	if state == nil {
		return false
	}
	raw, ok := state.Get(providerKey)
	provider, isProvider := raw.(*tokenProvider)
	if !ok || !isProvider || provider == nil {
		return false
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.materialized
}

// Rotate replaces the request's CSRF token and sends it in a new cookie, like
// Django's rotate_token on login. It does nothing without the middleware.
func Rotate(r *http.Request) {
	var provider *tokenProvider
	if state := web.State(r); state != nil {
		if raw, ok := state.Get(providerKey); ok {
			provider, _ = raw.(*tokenProvider)
		}
	}
	if provider == nil {
		provider, _ = r.Context().Value(providerKey).(*tokenProvider)
	}
	if provider == nil {
		return
	}
	token, err := Generate()
	if err != nil {
		return
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.token, provider.generated, provider.materialized = token, true, true
}

// EnsureCookie makes a view send the CSRF cookie even when its template does
// not use the token, like Django's ensure_csrf_cookie. Pages whose JavaScript
// reads the cookie need it.
func EnsureCookie(next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		Token(r.Request)
		next(w, r)
	}
}

// TemplateTokenValue returns a lazy value for the template context's
// csrf_token entry. It materialises a token only if a template actually
// renders it, falling back to fallback when the CSRF middleware is inactive.
type TemplateTokenValue struct {
	request  *http.Request
	fallback func() string
}

// NewTemplateTokenValue wraps r and an optional fallback token source.
func NewTemplateTokenValue(r *http.Request, fallback func() string) TemplateTokenValue {
	return TemplateTokenValue{request: r, fallback: fallback}
}

// String materialises the token on demand.
func (t TemplateTokenValue) String() string {
	if t.request != nil {
		if token := Token(t.request); token != "" {
			return token
		}
	}
	if t.fallback != nil {
		return t.fallback()
	}
	return ""
}

// TokenString is the explicit accessor used by template csrf tags.
func (t TemplateTokenValue) TokenString() string { return t.String() }

type lazyCSRFWriter struct {
	http.ResponseWriter
	provider    *tokenProvider
	secure      bool
	cookieSet   bool
	wroteHeader bool
}

func (w *lazyCSRFWriter) commitCookie() {
	w.provider.mu.Lock()
	used := w.provider.materialized
	w.provider.mu.Unlock()
	if used && !w.wroteHeader && !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Cookie") {
		w.Header().Add("Vary", "Cookie")
	}
	if w.cookieSet {
		return
	}
	if token, ok := w.provider.CookieToken(); ok {
		SetCookie(w.ResponseWriter, token, w.secure)
		w.cookieSet = true
	}
}

func (w *lazyCSRFWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.commitCookie()
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *lazyCSRFWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.commitCookie()
		w.wroteHeader = true
	}
	return w.ResponseWriter.Write(data)
}

func (w *lazyCSRFWriter) Flush() {
	if !w.wroteHeader {
		w.commitCookie()
		w.wroteHeader = true
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *lazyCSRFWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hijacker, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hijacker.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (w *lazyCSRFWriter) Push(target string, options *http.PushOptions) error {
	if pusher, ok := w.ResponseWriter.(http.Pusher); ok {
		return pusher.Push(target, options)
	}
	return http.ErrNotSupported
}

func (w *lazyCSRFWriter) ReadFrom(reader io.Reader) (int64, error) {
	if !w.wroteHeader {
		w.commitCookie()
		w.wroteHeader = true
	}
	if source, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(w.ResponseWriter, reader)
}

func (w *lazyCSRFWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
		provider := newTokenProvider(r)
		state, request := web.EnsureState(r)
		state.Set(providerKey, provider)
		safe := isSafeMethod(request.Method) || (exempt != nil && exempt(request)) || web.CSRFExempted(next, request)
		writer := &lazyCSRFWriter{ResponseWriter: w, provider: provider, secure: secureRequest(r)}
		defer writer.commitCookie()
		if safe {
			if request.Header.Get(TokenRequestHeader) != "" {
				provider.Token()
			}
			next.ServeHTTP(writer, request)
			return
		}
		if !originAllowed(request) {
			http.Error(writer, "CSRF verification failed: origin not trusted.", http.StatusForbidden)
			return
		}
		token := TokenFromCookie(r)
		if token == "" {
			http.Error(writer, "CSRF verification failed. Request aborted.", http.StatusForbidden)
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
					http.Error(writer, "Request body is too large.", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(writer, "Malformed form body.", http.StatusBadRequest)
				return
			}
			submitted = request.PostFormValue(FormField)
		}
		if submitted == "" || subtle.ConstantTimeCompare([]byte(submitted), []byte(token)) != 1 {
			http.Error(writer, "CSRF verification failed. Request aborted.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}
