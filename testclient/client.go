// Package testclient provides an HTTP client for exercising Foundry
// applications without starting a network server. It keeps cookies, supports
// redirects, CSRF tokens and session-based login.
package testclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/templates"
)

// ErrInvalidCredentials is returned by Login when authentication fails.
var ErrInvalidCredentials = errors.New("testclient: invalid username or password")

// ErrNoSessionStore is returned by Login when SessionStore is not configured.
var ErrNoSessionStore = errors.New("testclient: SessionStore is required for Login")

// Client runs HTTP requests directly against a handler.
type Client struct {
	// Handler receives every request.
	Handler http.Handler

	// BaseURL is used for relative paths. It defaults to http://testserver.
	BaseURL string

	// FollowRedirects follows Location headers for 3xx responses.
	FollowRedirects bool

	// EnforceCSRF obtains a CSRF token before unsafe requests and injects it.
	// When false, a token is still sent if the cookie is already present.
	EnforceCSRF bool

	// CSRFPath is fetched to obtain a token. It defaults to "/".
	CSRFPath string

	// SessionStore enables Login and Logout helpers.
	SessionStore sessions.Store

	// SessionCookieName defaults to "sessionid".
	SessionCookieName string

	// Jar holds the client cookies.
	Jar http.CookieJar

	// Headers are added to every request.
	Headers http.Header

	maxRedirects int
	sessionKey   string
}

// New returns a client for handler.
func New(handler http.Handler) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		Handler:           handler,
		BaseURL:           "http://testserver",
		CSRFPath:          "/",
		SessionCookieName: sessionCookieName(),
		Jar:               jar,
		Headers:           make(http.Header),
		maxRedirects:      10,
	}
}

// Response is a captured HTTP response with its body already read.
type Response struct {
	*http.Response
	Body []byte

	// Templates names the templates rendered for the request that produced
	// this response, in order.
	Templates []string
}

// Text returns the response body as a string.
func (r *Response) Text() string { return string(r.Body) }

// JSON decodes the response body into value.
func (r *Response) JSON(value any) error { return json.Unmarshal(r.Body, value) }

// RedirectURL returns the Location header as an absolute URL.
func (r *Response) RedirectURL() (*url.URL, error) {
	location := r.Header.Get("Location")
	if location == "" {
		return nil, errors.New("testclient: response has no Location header")
	}
	parsed, err := url.Parse(location)
	if err != nil {
		return nil, err
	}
	if parsed.IsAbs() {
		return parsed, nil
	}
	return r.Request.URL.Parse(location)
}

// RequestOption customises a request.
type RequestOption func(*http.Request)

// WithHeader sets a request header.
func WithHeader(name, value string) RequestOption {
	return func(request *http.Request) { request.Header.Set(name, value) }
}

// WithContentType sets the Content-Type header.
func WithContentType(value string) RequestOption { return WithHeader("Content-Type", value) }

// WithCookie adds a cookie.
func WithCookie(cookie *http.Cookie) RequestOption {
	return func(request *http.Request) { request.AddCookie(cookie) }
}

// Get performs a GET request. Optional url.Values are merged into the query.
func (c *Client) Get(path string, query ...url.Values) (*Response, error) {
	return c.Request(http.MethodGet, path, nil, query, nil, nil)
}

// Head performs a HEAD request.
func (c *Client) Head(path string, query ...url.Values) (*Response, error) {
	return c.Request(http.MethodHead, path, nil, query, nil, nil)
}

// Delete performs a DELETE request.
func (c *Client) Delete(path string, query ...url.Values) (*Response, error) {
	return c.Request(http.MethodDelete, path, nil, query, nil, nil)
}

// Post submits an application/x-www-form-urlencoded body.
func (c *Client) Post(path string, data url.Values, opts ...RequestOption) (*Response, error) {
	values := cloneValues(data)
	body, err := c.formBody(values)
	if err != nil {
		return nil, err
	}
	options := append([]RequestOption{WithContentType("application/x-www-form-urlencoded")}, opts...)
	return c.Request(http.MethodPost, path, bytes.NewReader(body), nil, nil, options)
}

// Put submits an application/x-www-form-urlencoded body.
func (c *Client) Put(path string, data url.Values, opts ...RequestOption) (*Response, error) {
	values := cloneValues(data)
	body, err := c.formBody(values)
	if err != nil {
		return nil, err
	}
	options := append([]RequestOption{WithContentType("application/x-www-form-urlencoded")}, opts...)
	return c.Request(http.MethodPut, path, bytes.NewReader(body), nil, nil, options)
}

// Patch submits an application/x-www-form-urlencoded body.
func (c *Client) Patch(path string, data url.Values, opts ...RequestOption) (*Response, error) {
	values := cloneValues(data)
	body, err := c.formBody(values)
	if err != nil {
		return nil, err
	}
	options := append([]RequestOption{WithContentType("application/x-www-form-urlencoded")}, opts...)
	return c.Request(http.MethodPatch, path, bytes.NewReader(body), nil, nil, options)
}

// PostJSON sends value as a JSON body.
func (c *Client) PostJSON(path string, value any, opts ...RequestOption) (*Response, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	options := append([]RequestOption{WithContentType("application/json")}, opts...)
	return c.Request(http.MethodPost, path, bytes.NewReader(body), nil, nil, options)
}

// Request performs an arbitrary method and path.
func (c *Client) Request(method, path string, body io.Reader, query []url.Values, cookies []*http.Cookie, opts []RequestOption) (*Response, error) {
	if c.Handler == nil {
		return nil, errors.New("testclient: nil Handler")
	}
	target, err := c.resolve(path, query)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(method, target.String(), body)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		request.Body = http.NoBody
	}
	for key, values := range c.Headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	for _, option := range opts {
		option(request)
	}
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	if c.Jar != nil {
		for _, cookie := range c.Jar.Cookies(target) {
			request.AddCookie(cookie)
		}
	}
	if err := c.prepareCSRF(request); err != nil {
		return nil, err
	}
	return c.execute(request)
}

// Do executes an already built request, applying the client's cookies and
// redirect policy.
func (c *Client) Do(request *http.Request) (*Response, error) {
	if c.Handler == nil {
		return nil, errors.New("testclient: nil Handler")
	}
	if request.URL.Host == "" {
		target, err := c.resolve(request.URL.Path, []url.Values{request.URL.Query()})
		if err != nil {
			return nil, err
		}
		request.URL = target
	}
	if c.Jar != nil {
		for _, cookie := range c.Jar.Cookies(request.URL) {
			request.AddCookie(cookie)
		}
	}
	if err := c.prepareCSRF(request); err != nil {
		return nil, err
	}
	return c.execute(request)
}

func (c *Client) execute(request *http.Request) (*Response, error) {
	for redirects := 0; ; redirects++ {
		recorder := newRecorder()
		var mu sync.Mutex
		var rendered []string
		c.Handler.ServeHTTP(recorder, request.WithContext(templates.WithRenderObserver(request.Context(), func(name string) {
			mu.Lock()
			rendered = append(rendered, name)
			mu.Unlock()
		})))
		response := recorder.response()
		mu.Lock()
		response.Templates = append([]string(nil), rendered...)
		mu.Unlock()
		response.Request = request
		if c.Jar != nil {
			c.Jar.SetCookies(request.URL, response.Cookies())
		}
		if !c.FollowRedirects || !isRedirect(response.StatusCode) {
			return response, nil
		}
		if redirects >= c.maxRedirects {
			return nil, errors.New("testclient: too many redirects")
		}
		location, err := response.RedirectURL()
		if err != nil {
			return response, nil
		}
		next, err := c.redirected(request, response.StatusCode, location)
		if err != nil {
			return nil, err
		}
		request = next
	}
}

// redirected builds the request that follows a redirect: 307 and 308 repeat
// the method and body, the others become a GET, and the cookies are read again
// because the redirecting response may have changed them.
func (c *Client) redirected(previous *http.Request, status int, location *url.URL) (*http.Request, error) {
	method, body := http.MethodGet, io.ReadCloser(http.NoBody)
	preserve := status == http.StatusTemporaryRedirect || status == http.StatusPermanentRedirect
	if preserve {
		method = previous.Method
		if previous.GetBody != nil {
			rewound, err := previous.GetBody()
			if err != nil {
				return nil, err
			}
			body = rewound
		}
	}
	next, err := http.NewRequest(method, location.String(), nil)
	if err != nil {
		return nil, err
	}
	next.Body, next.GetBody = body, previous.GetBody
	next.Header = previous.Header.Clone()
	if preserve {
		next.ContentLength = previous.ContentLength
	} else {
		next.Header.Del("Content-Type")
		next.GetBody = nil
	}
	next.Header.Del("Cookie")
	if c.Jar != nil {
		for _, cookie := range c.Jar.Cookies(next.URL) {
			next.AddCookie(cookie)
		}
	}
	if c.Jar == nil {
		for _, cookie := range previous.Cookies() {
			next.AddCookie(cookie)
		}
	}
	return next, nil
}

func (c *Client) prepareCSRF(request *http.Request) error {
	method := strings.ToUpper(request.Method)
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodTrace {
		return nil
	}
	token := c.CSRFToken()
	if token == "" && c.EnforceCSRF {
		if _, err := c.EnsureCSRF(); err != nil {
			return err
		}
		token = c.CSRFToken()
	}
	if token != "" && request.Header.Get(csrf.HeaderName) == "" {
		request.Header.Set(csrf.HeaderName, token)
	}
	return nil
}

func (c *Client) formBody(values url.Values) ([]byte, error) {
	if values == nil {
		values = make(url.Values)
	}
	if c.EnforceCSRF || c.CSRFToken() != "" {
		if c.CSRFToken() == "" {
			if _, err := c.EnsureCSRF(); err != nil {
				return nil, err
			}
		}
		if values.Get(csrf.FormField) == "" {
			values.Set(csrf.FormField, c.CSRFToken())
		}
	}
	return []byte(values.Encode()), nil
}

// EnsureCSRF fetches CSRFPath when necessary and returns the token.
func (c *Client) EnsureCSRF() (string, error) {
	if token := c.CSRFToken(); token != "" {
		return token, nil
	}
	path := c.CSRFPath
	if path == "" {
		path = "/"
	}
	response, err := c.Request(http.MethodGet, path, nil, nil, nil, []RequestOption{
		WithHeader(csrf.TokenRequestHeader, "1"),
	})
	if err != nil {
		return "", err
	}
	if response.StatusCode >= 400 {
		return "", errors.New("testclient: CSRF bootstrap request failed: " + response.Status)
	}
	token := c.CSRFToken()
	if token == "" {
		return "", errors.New("testclient: server did not set a CSRF cookie")
	}
	return token, nil
}

// CSRFToken returns the csrftoken cookie value, if any.
func (c *Client) CSRFToken() string {
	if c.Jar == nil {
		return ""
	}
	target, err := c.resolve("/", nil)
	if err != nil {
		return ""
	}
	for _, cookie := range c.Jar.Cookies(target) {
		if cookie.Name == csrf.CookieName {
			return cookie.Value
		}
	}
	return ""
}

// Cookies returns the cookies currently stored by the client.
func (c *Client) Cookies() []*http.Cookie {
	if c.Jar == nil {
		return nil
	}
	target, _ := c.resolve("/", nil)
	return c.Jar.Cookies(target)
}

// Cookie returns the value of a stored cookie.
func (c *Client) Cookie(name string) (string, bool) {
	for _, cookie := range c.Cookies() {
		if cookie.Name == name {
			return cookie.Value, true
		}
	}
	return "", false
}

// SetCookie stores a cookie on the client.
func (c *Client) SetCookie(cookie *http.Cookie) {
	if c.Jar == nil {
		return
	}
	target, _ := c.resolve("/", nil)
	c.Jar.SetCookies(target, []*http.Cookie{cookie})
}

// ClearCookies removes every stored cookie.
func (c *Client) ClearCookies() {
	jar, _ := cookiejar.New(nil)
	c.Jar = jar
}

// Login authenticates username/password and installs a session cookie.
func (c *Client) Login(ctx context.Context, username, password string) error {
	user, err := auth.Authenticate(ctx, username, password)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrInvalidCredentials
	}
	return c.ForceLogin(ctx, user)
}

// ForceLogin logs in an existing user without checking a password.
func (c *Client) ForceLogin(ctx context.Context, user *auth.User) error {
	if c.SessionStore == nil {
		return ErrNoSessionStore
	}
	if user == nil || user.ID == 0 {
		return errors.New("testclient: user is not saved")
	}
	key, err := sessions.NewKey()
	if err != nil {
		return err
	}
	values := map[string]any{
		auth.SessionKey:     auth.UserIDString(user.ID),
		auth.SessionHashKey: auth.SessionAuthHash(user),
	}
	if err := c.SessionStore.Save(ctx, key, values); err != nil {
		return err
	}
	c.sessionKey = key
	c.SetCookie(&http.Cookie{
		Name: c.SessionCookieName, Value: key, Path: "/", HttpOnly: true,
	})
	return nil
}

// Logout removes the current session.
func (c *Client) Logout(ctx context.Context) error {
	key := c.sessionKey
	if key == "" {
		key, _ = c.Cookie(c.SessionCookieName)
	}
	if key != "" && c.SessionStore != nil {
		if err := c.SessionStore.Delete(ctx, key); err != nil {
			return err
		}
	}
	c.sessionKey = ""
	c.SetCookie(&http.Cookie{
		Name: c.SessionCookieName, Value: "", Path: "/", MaxAge: -1,
	})
	return nil
}

func (c *Client) resolve(path string, query []url.Values) (*url.URL, error) {
	base := c.BaseURL
	if base == "" {
		base = "http://testserver"
	}
	var target *url.URL
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		parsed, err := url.Parse(path)
		if err != nil {
			return nil, err
		}
		target = parsed
	} else {
		baseURL, err := url.Parse(strings.TrimSuffix(base, "/") + "/")
		if err != nil {
			return nil, err
		}
		relative := strings.TrimPrefix(path, "/")
		relative, fragment, _ := strings.Cut(relative, "#")
		relative, rawQuery, _ := strings.Cut(relative, "?")
		target = baseURL.ResolveReference(&url.URL{Path: relative})
		target.RawQuery, target.Fragment = rawQuery, fragment
	}
	if len(query) > 0 {
		values := target.Query()
		for _, extra := range query {
			for key, list := range extra {
				for _, value := range list {
					values.Add(key, value)
				}
			}
		}
		target.RawQuery = values.Encode()
	}
	return target, nil
}

func cloneValues(values url.Values) url.Values {
	if values == nil {
		return make(url.Values)
	}
	out := make(url.Values, len(values))
	for key, list := range values {
		out[key] = append([]string(nil), list...)
	}
	return out
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// sessionCookieName follows Settings.SessionCookieName.
func sessionCookieName() string {
	if settings, ok := conf.Lookup(); ok && settings.SessionCookieName != "" {
		return settings.SessionCookieName
	}
	return "sessionid"
}
