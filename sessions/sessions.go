// Package sessions provides database-backed and signed-cookie sessions.
package sessions

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// Store persists session data by key.
type Store interface {
	Load(ctx context.Context, key string) (map[string]any, bool, error)
	Save(ctx context.Context, key string, data map[string]any) error
	Delete(ctx context.Context, key string) error
}

// Session is the per-request session state.
type Session struct {
	key         string
	previousKey string
	values      map[string]any
	modified    bool
	isNew       bool

	codec       *cookieCodec
	cookieValue string
	loaded      bool
}

// ensureLoaded decodes a signed-cookie session on first access. Anonymous
// requests that never read or write session data avoid the base64/HMAC/JSON
// work entirely.
func (s *Session) ensureLoaded() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.codec == nil {
		return
	}
	values, err := s.codec.decode(s.cookieValue)
	if err != nil {
		s.key = ""
		s.previousKey = ""
		s.values = nil
		s.isNew = true
		return
	}
	s.values = values
}

// ID returns the session key.
func (s *Session) ID() string {
	s.ensureLoaded()
	return s.key
}

// Get reads a value.
func (s *Session) Get(key string) (any, bool) {
	s.ensureLoaded()
	value, ok := s.values[key]
	return value, ok
}

// CycleKey rotates the session key so a pre-authentication session ID cannot
// be reused after login. The old server-side entry is removed when the session
// is saved.
func (s *Session) CycleKey() error {
	key, err := newKey()
	if err != nil {
		return err
	}
	if !s.loaded && s.cookieValue != "" {
		s.previousKey = s.cookieValue
	} else if s.key != "" {
		s.previousKey = s.key
	}
	s.key = key
	s.isNew = true
	s.modified = true
	return nil
}

// Set writes a value.
func (s *Session) Set(key string, value any) {
	s.ensureLoaded()
	if s.values == nil {
		s.values = make(map[string]any)
	}
	s.values[key] = value
	s.modified = true
}

// Delete removes a value.
func (s *Session) Delete(key string) {
	s.ensureLoaded()
	if s.values == nil {
		s.values = make(map[string]any)
	}
	delete(s.values, key)
	s.modified = true
}

// Values returns a copy of the session data.
func (s *Session) Values() map[string]any {
	s.ensureLoaded()
	out := make(map[string]any, len(s.values))
	for key, value := range s.values {
		out[key] = value
	}
	return out
}

// expiryKey holds the per-session lifetime in seconds set by SetExpiry.
const expiryKey = "_session_expiry"

// SetExpiry overrides the manager's MaxAge for this session, like Django's
// set_expiry. Zero makes the cookie expire when the browser closes (the stored
// data still lasts MaxAge); a negative value restores the default.
func (s *Session) SetExpiry(age time.Duration) {
	if age < 0 {
		s.Delete(expiryKey)
		return
	}
	s.Set(expiryKey, int64(age/time.Second))
}

// expiry returns the lifetime stored in values. Numbers decoded from JSON
// arrive as float64.
func expiry(values map[string]any) (time.Duration, bool) {
	switch seconds := values[expiryKey].(type) {
	case int64:
		return time.Duration(seconds) * time.Second, true
	case float64:
		return time.Duration(seconds) * time.Second, true
	}
	return 0, false
}

// expiresKey carries, inside a signed cookie, the moment it stops being valid.
// The browser's Max-Age alone would not stop a copied cookie from being replayed.
const expiresKey = "_session_expires"

// storageAge is how long the data of a session stays valid on the server: its
// SetExpiry, else the SessionCookieAge setting when maxAge is the default, else
// maxAge.
func storageAge(values map[string]any, maxAge time.Duration) time.Duration {
	if custom, ok := expiry(values); ok && custom > 0 {
		return custom
	}
	if maxAge == 0 {
		maxAge = defaultMaxAge
	}
	if settings, ok := conf.Lookup(); ok && settings.SessionCookieAge > 0 && maxAge == defaultMaxAge {
		return settings.SessionCookieAge
	}
	return maxAge
}

// Empty reports whether the session has no values.
func (s *Session) Empty() bool {
	s.ensureLoaded()
	return len(s.values) == 0
}

type contextKey struct{}

var sessionKey contextKey

// FromContext returns the session attached to a request, if any.
func FromContext(r *http.Request) *Session {
	if state := web.State(r); state != nil {
		if raw, ok := state.Get(sessionKey); ok {
			if session, ok := raw.(*Session); ok {
				return session
			}
		}
	}
	session, _ := r.Context().Value(sessionKey).(*Session)
	return session
}

// Manager loads and saves sessions around each request.
type Manager struct {
	Store      Store
	CookieName string
	MaxAge     time.Duration
	Secure     bool

	codec *cookieCodec
}

// NewManager returns a manager for a store.
func NewManager(store Store) *Manager {
	manager := &Manager{
		Store:      store,
		CookieName: defaultCookieName,
		MaxAge:     defaultMaxAge,
	}
	if settings, ok := conf.Lookup(); ok {
		manager.Secure = settings.SessionCookieSecure
	}
	return manager
}

// NewCookieManager returns a signed-cookie session manager.
func NewCookieManager(secret string) *Manager {
	manager := &Manager{
		CookieName: defaultCookieName,
		MaxAge:     defaultMaxAge,
		codec:      &cookieCodec{secret: []byte(secret)},
	}
	if settings, ok := conf.Lookup(); ok {
		manager.Secure = settings.SessionCookieSecure
	}
	return manager
}

// Process implements conf.Middleware.
func (m *Manager) Process(next http.Handler) http.Handler {
	return m.Middleware(next)
}

// Middleware loads the session before the handler and saves it afterwards.
// The response is buffered so that the session cookie can be added before the
// handler writes its headers.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := m.load(r)
		if err != nil {
			http.Error(w, "session: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_, cookieErr := r.Cookie(m.cookieName())
		incomingCookie := cookieErr == nil
		state, request := web.EnsureState(r)
		state.Set(sessionKey, session)
		if web.IsStreamingRequest(r) {
			proxy := &streamingProxy{
				ResponseWriter: w, manager: m, request: r, session: session,
				header: make(http.Header),
			}
			if incomingCookie {
				addVaryCookie(proxy.header)
			}
			writer := http.ResponseWriter(proxy)
			if hijacker, ok := w.(http.Hijacker); ok {
				writer = &streamingHijackProxy{streamingProxy: proxy, hijacker: hijacker}
			}
			next.ServeHTTP(web.WrapResponseWriterFor(writer, w), request)
			if !proxy.wrote && !proxy.hijacked {
				proxy.WriteHeader(http.StatusOK)
			}
			return
		}
		proxy := acquireResponseProxy()
		proxy.stream = func() {
			if incomingCookie {
				addVaryCookie(proxy.header)
			}
			if err := m.save(proxy.header, r, session); err != nil {
				web.ReportServerError(r, fmt.Errorf("sessions: save: %w", err))
			}
			proxy.flush(w)
			proxy.target = w
		}
		next.ServeHTTP(proxy, request)
		if proxy.target != nil {
			// Already sent while the handler ran.
			releaseResponseProxy(proxy)
			return
		}
		if incomingCookie {
			addVaryCookie(proxy.header)
		}
		if err := m.save(proxy.header, r, session); err != nil {
			web.ReportServerError(r, fmt.Errorf("sessions: save: %w", err))
			proxy.flush(w)
			releaseResponseProxy(proxy)
			return
		}
		proxy.flush(w)
		releaseResponseProxy(proxy)
	})
}

var responseProxyPool = sync.Pool{
	New: func() any { return &responseProxy{header: make(http.Header)} },
}

func acquireResponseProxy() *responseProxy {
	proxy := responseProxyPool.Get().(*responseProxy)
	proxy.status = 0
	proxy.wrote = false
	proxy.body.Reset()
	clear(proxy.header)
	proxy.stream, proxy.target = nil, nil
	return proxy
}

func releaseResponseProxy(proxy *responseProxy) {
	if proxy.body.Cap() > 64<<10 {
		return
	}
	proxy.body.Reset()
	clear(proxy.header)
	proxy.status = 0
	proxy.wrote = false
	proxy.stream, proxy.target = nil, nil
	responseProxyPool.Put(proxy)
}

// responseProxy buffers a response so headers can be added after the handler.
type responseProxy struct {
	header http.Header
	status int
	wrote  bool
	body   bytes.Buffer

	// stream saves the session and sends what is buffered; target then
	// receives the rest of the response.
	stream func()
	target http.ResponseWriter
}

// Flush stops buffering, so that a handler streaming its response reaches the
// client. Later changes to the session cookie cannot be sent.
func (p *responseProxy) Flush() {
	if p.target == nil {
		p.stream()
	}
	if flusher, ok := p.target.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (p *responseProxy) Header() http.Header { return p.header }

func (p *responseProxy) WriteHeader(status int) {
	if p.wrote {
		return
	}
	p.status = status
	p.wrote = true
}

func (p *responseProxy) Write(data []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if p.target != nil {
		return p.target.Write(data)
	}
	return p.body.Write(data)
}

// streamingProxy writes through immediately so SSE and other streaming
// responses keep working. The session cookie is saved before the first write.
type streamingProxy struct {
	http.ResponseWriter
	manager  *Manager
	request  *http.Request
	session  *Session
	header   http.Header
	wrote    bool
	hijacked bool
}

// streamingHijackProxy exposes Hijack only when the underlying writer
// supports it, while recording that the connection was taken over by the
// handler (for example a WebSocket upgrade). Once hijacked, the middleware
// must not write a response on the connection.
type streamingHijackProxy struct {
	*streamingProxy
	hijacker http.Hijacker
}

func (p *streamingHijackProxy) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	connection, buffer, err := p.hijacker.Hijack()
	if err == nil {
		p.hijacked = true
	}
	return connection, buffer, err
}

func (p *streamingProxy) Header() http.Header { return p.header }

func (p *streamingProxy) WriteHeader(status int) {
	if p.wrote {
		return
	}
	p.wrote = true
	_ = p.manager.save(p.header, p.request, p.session)
	for key, values := range p.header {
		p.ResponseWriter.Header()[key] = append([]string(nil), values...)
	}
	p.ResponseWriter.WriteHeader(status)
}

func (p *streamingProxy) Write(data []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	return p.ResponseWriter.Write(data)
}

func (p *streamingProxy) Flush() {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if flusher, ok := p.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (p *streamingProxy) ReadFrom(reader io.Reader) (int64, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if source, ok := p.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(streamingWriterOnly{p}, reader)
}

func (p *streamingProxy) Unwrap() http.ResponseWriter { return p.ResponseWriter }

type streamingWriterOnly struct{ io.Writer }

func (p *responseProxy) flush(w http.ResponseWriter) {
	for key, values := range p.header {
		w.Header()[key] = values
	}
	status := p.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(p.body.Bytes())
}

func (m *Manager) load(r *http.Request) (*Session, error) {
	if m.codec != nil {
		cookie, err := r.Cookie(m.cookieName())
		if err != nil || cookie.Value == "" {
			return &Session{isNew: true, loaded: true}, nil
		}
		return &Session{
			key:         cookie.Value,
			codec:       m.codec,
			cookieValue: cookie.Value,
		}, nil
	}
	cookie, err := r.Cookie(m.cookieName())
	if err != nil || cookie.Value == "" {
		key, err := newKey()
		if err != nil {
			return nil, err
		}
		return &Session{key: key, isNew: true, loaded: true}, nil
	}
	values, found, err := m.Store.Load(r.Context(), cookie.Value)
	if err != nil {
		return nil, err
	}
	if !found {
		key, err := newKey()
		if err != nil {
			return nil, err
		}
		return &Session{key: key, isNew: true, loaded: true}, nil
	}
	return &Session{key: cookie.Value, values: values, loaded: true}, nil
}

func (m *Manager) save(headers http.Header, r *http.Request, session *Session) error {
	if !session.modified && !m.renews(session) {
		return nil
	}
	if m.codec != nil {
		stamped := maps.Clone(session.values)
		if stamped == nil {
			stamped = map[string]any{}
		}
		stamped[expiresKey] = time.Now().Add(storageAge(session.values, m.MaxAge)).Unix()
		encoded, err := m.codec.encode(stamped)
		if err != nil {
			return err
		}
		m.appendCookie(headers, encoded, m.cookieAge(session.values))
		session.previousKey = ""
		return nil
	}
	if session.Empty() {
		if err := m.Store.Delete(r.Context(), session.key); err != nil {
			return err
		}
		if session.previousKey != "" && session.previousKey != session.key {
			_ = m.Store.Delete(r.Context(), session.previousKey)
		}
		m.appendClearCookie(headers)
		session.previousKey = ""
		return nil
	}
	if err := m.Store.Save(r.Context(), session.key, session.values); err != nil {
		return err
	}
	m.appendCookie(headers, session.key, m.cookieAge(session.values))
	if session.previousKey != "" && session.previousKey != session.key {
		if err := m.Store.Delete(r.Context(), session.previousKey); err != nil {
			return err
		}
	}
	session.previousKey = ""
	return nil
}

func addVaryCookie(header http.Header) {
	for _, value := range header.Values("Vary") {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "Cookie") {
				return
			}
		}
	}
	header.Add("Vary", "Cookie")
}

const (
	defaultCookieName = "sessionid"
	defaultMaxAge     = 30 * 24 * time.Hour
)

// The cookie settings are read per request, not when the manager is built:
// managers are often package variables created before Configure runs. A value
// set on the manager wins over the setting.

func (m *Manager) cookieName() string {
	if settings, ok := conf.Lookup(); ok && settings.SessionCookieName != "" && m.CookieName == defaultCookieName {
		return settings.SessionCookieName
	}
	return m.CookieName
}

func (m *Manager) cookieAge(values map[string]any) time.Duration {
	if age, ok := expiry(values); ok {
		return age
	}
	if settings, ok := conf.Lookup(); ok {
		if settings.SessionExpireAtBrowserClose {
			return 0
		}
		if settings.SessionCookieAge > 0 && m.MaxAge == defaultMaxAge {
			return settings.SessionCookieAge
		}
	}
	return m.MaxAge
}

// renews reports whether an unchanged session is saved again to push its
// expiry forward.
func (m *Manager) renews(session *Session) bool {
	settings, ok := conf.Lookup()
	return ok && settings.SessionSaveEveryRequest && !session.isNew && !session.Empty()
}

// baseCookie carries the attributes shared by setting and clearing the cookie.
func (m *Manager) baseCookie() *http.Cookie {
	cookie := &http.Cookie{
		Name:     m.cookieName(),
		Path:     "/",
		HttpOnly: true,
		Secure:   m.Secure,
		SameSite: http.SameSiteLaxMode,
	}
	if settings, ok := conf.Lookup(); ok {
		cookie.Secure = m.Secure || settings.SessionCookieSecure
		cookie.Domain = settings.SessionCookieDomain
		if settings.SessionCookiePath != "" {
			cookie.Path = settings.SessionCookiePath
		}
		switch strings.ToLower(settings.SessionCookieSameSite) {
		case "strict":
			cookie.SameSite = http.SameSiteStrictMode
		case "none":
			cookie.SameSite = http.SameSiteNoneMode
		}
	}
	return cookie
}

func (m *Manager) appendCookie(headers http.Header, value string, age time.Duration) {
	addVaryCookie(headers)
	cookie := m.baseCookie()
	cookie.Value, cookie.MaxAge = value, int(age.Seconds())
	headers.Add("Set-Cookie", cookie.String())
}

func (m *Manager) appendClearCookie(headers http.Header) {
	addVaryCookie(headers)
	cookie := m.baseCookie()
	cookie.MaxAge, cookie.Expires = -1, time.Unix(0, 0)
	headers.Add("Set-Cookie", cookie.String())
}

// NewKey returns a fresh opaque session key.
func NewKey() (string, error) { return newKey() }

func newKey() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

// DBStore persists sessions in the foundry_session table.
type DBStore struct {
	conn   db.DB
	MaxAge time.Duration
	mu     sync.Mutex
}

// NewDBStore creates the session table when needed.
func NewDBStore(ctx context.Context, conn db.DB) (*DBStore, error) {
	store := &DBStore{conn: conn, MaxAge: defaultMaxAge}
	idType, keyType, dataType, expiryType := "BIGSERIAL PRIMARY KEY", "TEXT", "TEXT", "TIMESTAMPTZ"
	dialect := strings.ToLower(conn.Dialect().Name())
	switch dialect {
	case "sqlite":
		idType, expiryType = "INTEGER PRIMARY KEY", "TEXT"
	case "mysql":
		// TEXT holds only 64 KiB and needs a prefix length to be indexed.
		idType, keyType, dataType, expiryType = "BIGINT AUTO_INCREMENT PRIMARY KEY", "VARCHAR(200)", "LONGTEXT", "DATETIME(6)"
	}
	inlineIndex := ""
	if dialect == "mysql" {
		inlineIndex = ", INDEX foundry_session_key (session_key)"
	}
	statement := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS foundry_session (
		id %s,
		session_key %s NOT NULL,
		data %s NOT NULL,
		expires %s NOT NULL%s
	)`, idType, keyType, dataType, expiryType, inlineIndex)
	if _, err := conn.Exec(ctx, statement); err != nil {
		return nil, err
	}
	if dialect == "postgres" {
		if _, err := conn.Exec(ctx, "CREATE INDEX IF NOT EXISTS foundry_session_key ON foundry_session (session_key)"); err != nil {
			return nil, err
		}
	}
	_ = orm.TryRegister[sessionRecord]()
	return store, nil
}

type sessionRecord struct {
	orm.Model
	SessionKey string    `foundry:"CharField,max_length=200,column=session_key"`
	Data       string    `foundry:"TextField,column=data"`
	Expires    time.Time `foundry:"DateTimeField,column=expires"`
}

func (sessionRecord) Meta() orm.Meta {
	return orm.Meta{TableName: "foundry_session"}
}

// Load implements Store.
func (s *DBStore) Load(ctx context.Context, key string) (map[string]any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = orm.WithDatabase(ctx, s.conn)
	record, err := orm.Objects[sessionRecord]().Filter("SessionKey", key).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !record.Expires.IsZero() && record.Expires.Before(time.Now()) {
		_, _ = orm.Objects[sessionRecord]().Filter("SessionKey", key).Delete(ctx)
		return nil, false, nil
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(record.Data), &values); err != nil {
		return nil, false, err
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, true, nil
}

// Save implements Store.
func (s *DBStore) Save(ctx context.Context, key string, values map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = orm.WithDatabase(ctx, s.conn)
	encoded, err := json.Marshal(values)
	if err != nil {
		return err
	}
	expires := time.Now().Add(storageAge(values, s.MaxAge))
	record, err := orm.Objects[sessionRecord]().Filter("SessionKey", key).First(ctx)
	if err == nil {
		record.Data = string(encoded)
		record.Expires = expires
		return orm.Save(ctx, record)
	}
	if !errors.Is(err, errs.ErrDoesNotExist) {
		return err
	}
	return orm.Create(ctx, &sessionRecord{
		SessionKey: key,
		Data:       string(encoded),
		Expires:    expires,
	})
}

// Delete implements Store.
func (s *DBStore) Delete(ctx context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = orm.WithDatabase(ctx, s.conn)
	_, err := orm.Objects[sessionRecord]().Filter("SessionKey", key).Delete(ctx)
	return err
}

// DeleteExpired removes sessions whose expiry is in the past and returns the
// number of deleted rows.
func (s *DBStore) DeleteExpired(ctx context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = orm.WithDatabase(ctx, s.conn)
	return orm.Objects[sessionRecord]().Filter("Expires__lt", time.Now()).Delete(ctx)
}

// DeleteUserSessions deletes every stored session belonging to userID. It is
// used by authentication after password changes and resets.
func (s *DBStore) DeleteUserSessions(ctx context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = orm.WithDatabase(ctx, s.conn)
	records, err := orm.Objects[sessionRecord]().All(ctx)
	if err != nil {
		return err
	}
	for _, record := range records {
		var values map[string]any
		if err := json.Unmarshal([]byte(record.Data), &values); err != nil {
			continue
		}
		if sessionUserID(values[authSessionUserKey]) != userID {
			continue
		}
		if _, err := orm.Objects[sessionRecord]().Filter("ID", record.ID).Delete(ctx); err != nil {
			return err
		}
	}
	return nil
}

const authSessionUserKey = "_auth_user_id"

func sessionUserID(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	}
	return ""
}

// cookieCodec signs and verifies session cookies.
type cookieCodec struct {
	secret []byte
}

func (c *cookieCodec) encode(values map[string]any) (string, error) {
	if _, stamped := values[expiresKey]; !stamped {
		values = maps.Clone(values)
		if values == nil {
			values = map[string]any{}
		}
		values[expiresKey] = time.Now().Add(storageAge(values, defaultMaxAge)).Unix()
	}
	payload, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, c.secret)
	mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + signature, nil
}

func (c *cookieCodec) decode(value string) (map[string]any, error) {
	encoded, signature, ok := strings.Cut(value, ".")
	if !ok {
		return nil, errors.New("sessions: malformed cookie")
	}
	mac := hmac.New(sha256.New, c.secret)
	mac.Write([]byte(encoded))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return nil, errors.New("sessions: invalid cookie signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err := json.Unmarshal(payload, &values); err != nil {
		return nil, err
	}
	expires, ok := values[expiresKey].(float64)
	if !ok || time.Now().Unix() >= int64(expires) {
		return nil, errors.New("sessions: expired cookie")
	}
	delete(values, expiresKey)
	return values, nil
}
