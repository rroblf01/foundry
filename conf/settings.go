// Package conf holds Foundry's project configuration, the counterpart of
// Django's settings.py module.
//
// A project defines its settings as a value of type Settings and hands it to
// foundry.Execute:
//
//	var Settings = foundry.Settings{
//		SecretKey:     os.Getenv("FOUNDRY_SECRET_KEY"),
//		Debug:         true,
//		InstalledApps: []string{"github.com/acme/blog"},
//		Databases: map[string]foundry.Database{
//			"default": {
//				Engine:   foundry.EnginePostgres,
//				Name:     "blog",
//				User:     "blog",
//				Password: "blog",
//				Host:     "127.0.0.1",
//				Port:     5432,
//			},
//		},
//	}
package conf

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	_ "time/tzdata" // embed the IANA database so time zones work everywhere

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/errs"
)

// Database engines supported by Foundry.
const (
	// EnginePostgres selects the built-in PostgreSQL driver.
	EnginePostgres = "postgres"

	// EngineSQLite selects the built-in SQLite engine.
	EngineSQLite = "sqlite"

	// EngineMySQL selects the built-in MySQL/MariaDB driver.
	EngineMySQL = "mysql"

	// DefaultPostgresPort is used when Database.Port is zero.
	DefaultPostgresPort = 5432

	// DefaultMySQLPort is used when Database.Port is zero.
	DefaultMySQLPort = 3306
)

// Database describes a single database connection.
type Database struct {
	// Engine is EnginePostgres or EngineSQLite. "postgresql" and "sqlite3"
	// are accepted as aliases.
	Engine string

	// Name is the database name for PostgreSQL. For SQLite it is used as the
	// file path when Path is empty.
	Name string

	// User and Password authenticate against PostgreSQL.
	User     string
	Password string

	// Host and Port locate the PostgreSQL server. They default to 127.0.0.1
	// and 5432.
	Host string
	Port int

	// Path is the SQLite database file. Use ":memory:" for an in-memory
	// database.
	Path string

	// Options carries driver specific settings such as sslmode.
	Options map[string]string

	// MaxOpenConns limits the size of the connection pool. Zero selects the
	// default of 10; -1 means unlimited.
	MaxOpenConns int

	// MaxIdleConns is the number of idle connections kept around. Zero
	// selects the default of 5.
	MaxIdleConns int

	// ConnMaxLifetime is the maximum age of a pooled connection. Zero means
	// no limit.
	ConnMaxLifetime time.Duration

	// TestName overrides the database name used by the test runner.
	TestName string

	// DSN is an optional postgres://, postgresql://, mysql:// or mariadb://
	// URL. Normalize parses it into the connection fields and query Options;
	// explicit fields already set are preserved.
	DSN string
}

// applyDSN parses a URL DSN and fills any fields not explicitly configured.
func (d *Database) applyDSN() error {
	dsn := strings.TrimSpace(d.DSN)
	parsed, err := url.Parse(dsn)
	if err != nil {
		return errs.ImproperlyConfigured("invalid database DSN: %v", err)
	}
	var inferredEngine string
	switch strings.ToLower(parsed.Scheme) {
	case "postgres", "postgresql":
		inferredEngine = EnginePostgres
	case "mysql", "mariadb":
		inferredEngine = EngineMySQL
	default:
		return errs.ImproperlyConfigured("unsupported database DSN scheme %q", parsed.Scheme)
	}
	if d.Engine == "" {
		d.Engine = inferredEngine
	} else {
		engine := strings.ToLower(strings.TrimSpace(d.Engine))
		switch engine {
		case "pg", "postgresql":
			engine = EnginePostgres
		case "mariadb":
			engine = EngineMySQL
		}
		if engine != inferredEngine {
			return errs.ImproperlyConfigured("database engine %q does not match DSN scheme %q", d.Engine, parsed.Scheme)
		}
	}
	if d.Host == "" {
		d.Host = parsed.Hostname()
	}
	if d.Port == 0 && parsed.Port() != "" {
		port, err := strconv.Atoi(parsed.Port())
		if err != nil {
			return errs.ImproperlyConfigured("invalid database DSN port %q", parsed.Port())
		}
		d.Port = port
	}
	if d.User == "" && parsed.User != nil {
		d.User = parsed.User.Username()
	}
	if d.Password == "" && parsed.User != nil {
		if password, ok := parsed.User.Password(); ok {
			d.Password = password
		}
	}
	if d.Name == "" {
		d.Name = strings.TrimPrefix(parsed.Path, "/")
	}
	if d.Options == nil {
		d.Options = make(map[string]string)
	}
	for key, values := range parsed.Query() {
		if _, exists := d.Options[key]; exists || len(values) == 0 {
			continue
		}
		d.Options[key] = values[len(values)-1]
	}
	return nil
}

// Normalize validates the configuration and applies engine defaults. It is
// called automatically by Configure.
func (d *Database) Normalize() error {
	d.Engine = strings.ToLower(strings.TrimSpace(d.Engine))
	if strings.TrimSpace(d.DSN) != "" {
		if err := d.applyDSN(); err != nil {
			return err
		}
	}
	switch d.Engine {
	case "postgresql", "pg":
		d.Engine = EnginePostgres
	case "sqlite3":
		d.Engine = EngineSQLite
	case "mariadb":
		d.Engine = EngineMySQL
	}

	switch d.Engine {
	case EnginePostgres:
		if strings.TrimSpace(d.Name) == "" {
			return errs.ImproperlyConfigured("postgres databases require a Name")
		}
		if strings.TrimSpace(d.User) == "" {
			return errs.ImproperlyConfigured("postgres databases require a User")
		}
		if d.Host == "" {
			d.Host = "127.0.0.1"
		}
		if d.Port == 0 {
			d.Port = DefaultPostgresPort
		}
		if d.Port < 1 || d.Port > 65535 {
			return errs.ImproperlyConfigured("postgres port %d is out of range", d.Port)
		}
	case EngineMySQL:
		if strings.TrimSpace(d.Name) == "" {
			return errs.ImproperlyConfigured("mysql databases require a Name")
		}
		if strings.TrimSpace(d.User) == "" {
			return errs.ImproperlyConfigured("mysql databases require a User")
		}
		if d.Host == "" {
			d.Host = "127.0.0.1"
		}
		if d.Port == 0 {
			d.Port = DefaultMySQLPort
		}
		if d.Port < 1 || d.Port > 65535 {
			return errs.ImproperlyConfigured("mysql port %d is out of range", d.Port)
		}
	case EngineSQLite:
		if d.Path == "" {
			d.Path = d.Name
		}
		if strings.TrimSpace(d.Path) == "" {
			return errs.ImproperlyConfigured("sqlite databases require a Path (or a Name used as the path)")
		}
	case "":
		return errs.ImproperlyConfigured("database engine is required (postgres, mysql or sqlite)")
	default:
		return errs.ImproperlyConfigured("unsupported database engine %q", d.Engine)
	}

	if d.MaxOpenConns == 0 {
		d.MaxOpenConns = 10
	}
	if d.MaxIdleConns == 0 {
		d.MaxIdleConns = 5
	}
	if d.MaxIdleConns > d.MaxOpenConns && d.MaxOpenConns > 0 {
		d.MaxIdleConns = d.MaxOpenConns
	}
	return nil
}

// Middleware is the Foundry counterpart of Django's middleware: it wraps an
// http.Handler and returns a new one. Middleware runs in the order it appears
// in Settings.Middleware, so the first entry is the outermost layer.
type Middleware interface {
	Process(next http.Handler) http.Handler
}

// MiddlewareFunc adapts a plain function to the Middleware interface.
type MiddlewareFunc func(next http.Handler) http.Handler

// Process implements Middleware.
func (f MiddlewareFunc) Process(next http.Handler) http.Handler { return f(next) }

// TemplateDir points the template engine at a directory. When AppDirs is true
// the engine also looks for a "templates" directory inside every installed
// application, like Django's APP_DIRS option.
type TemplateDir struct {
	// Dir is the filesystem directory holding the templates.
	Dir string

	// AppDirs enables per-application template discovery.
	AppDirs bool
}

// DrainController is implemented by web.Drain. It is declared here so Settings
// can share shutdown state without importing the web package.
type DrainController interface {
	Start()
	Draining() bool
	Done() <-chan struct{}
	OnStart(func())
	WithContext(context.Context) context.Context
	Middleware(http.Handler) http.Handler
}

// Settings is the complete configuration of a Foundry project. Its zero value
// is not usable; at minimum SecretKey, InstalledApps and Databases must be set.
type Settings struct {
	// SecretKey signs sessions, CSRF tokens and password reset tokens. It must
	// be at least 32 characters long when Debug is false.
	SecretKey string

	// Debug enables detailed error pages and development behaviour.
	Debug bool

	// SilencedSystemChecks lists check IDs ("security.W004") that the "check"
	// command does not report.
	SilencedSystemChecks []string

	// AllowedHosts is the list of host names the server accepts. When Debug
	// is true and the list is empty, localhost is allowed.
	AllowedHosts []string

	// SiteURL is the public address of the site, such as
	// "https://example.com". Links sent by email are built on it.
	SiteURL string

	// InstalledApps lists the import paths of the applications that make up
	// the project. Each one must be imported, and therefore registered, by the
	// project's main package.
	InstalledApps []string

	// Databases maps a connection alias to its configuration. The alias
	// "default" is mandatory.
	Databases map[string]Database

	// Middleware is applied in order, outermost first.
	Middleware []Middleware

	// Templates lists the template directories.
	Templates []TemplateDir

	// TimeZone is an IANA time zone name such as "Europe/Madrid". It defaults
	// to UTC.
	TimeZone string

	// UseTZ stores timestamps in UTC and converts them for display.
	UseTZ bool

	// LanguageCode is the default language, for example "en-us".
	LanguageCode string

	// DisableL10N renders dates and times in templates as plain
	// "2006-01-02 15:04:05-07:00" text instead of the active language's
	// DATE_FORMAT, TIME_FORMAT and DATETIME_FORMAT. {% localize off %} and
	// |unlocalize do the same for part of a template.
	DisableL10N bool

	// Languages lists the languages the site offers, Django's LANGUAGES. It
	// limits LocaleMiddleware and names the prefixes of web.I18nPatterns.
	// Empty means only LanguageCode.
	Languages []Language

	// MessageLevel is the lowest level messages.Add records: "debug", "info"
	// (the default), "success", "warning" or "error".
	MessageLevel string

	// LocalePaths lists directories containing <locale>/LC_MESSAGES/*.po and
	// *.mo files. Commands fall back to "locale" when it is empty.
	LocalePaths []string

	// StaticURL is the URL prefix for static files. It defaults to "/static/".
	StaticURL string

	// StaticRoot is the directory collectstatic writes to. It defaults to
	// "staticfiles".
	StaticRoot string

	// StaticFilesDirs lists extra static-file roots, searched before app
	// static directories.
	StaticFilesDirs []string

	// MediaRoot is the directory uploaded files are stored in and MediaURL the
	// address they are served from. When either is set they configure
	// files.DefaultStorage (defaulting to "media" and "/media/"), and
	// runserver serves them with Debug.
	MediaRoot string
	MediaURL  string

	// DefaultAutoField is the field type used for automatically added primary
	// keys. It defaults to "BigAutoField".
	DefaultAutoField string

	// EmailBackend selects the mail backend: "console", "smtp" or "locmem".
	// It defaults to "console".
	EmailBackend string

	// EmailHost, EmailPort, EmailUsername and EmailPassword configure SMTP.
	EmailHost     string
	EmailPort     int
	EmailUsername string
	EmailPassword string

	// EmailUseTLS enables STARTTLS and EmailUseSSL enables implicit TLS.
	EmailUseTLS bool
	EmailUseSSL bool

	// EmailTimeout bounds SMTP dialing and I/O. Zero selects 10 seconds.
	EmailTimeout time.Duration

	// DefaultFromEmail is the sender used when a message has no From address.
	DefaultFromEmail string

	// EmailFailSilently suppresses email delivery errors.
	EmailFailSilently bool

	// Admins and Managers receive email.MailAdmins and email.MailManagers.
	Admins   []string
	Managers []string
	// ServerEmail is the sender of those messages; it defaults to
	// DefaultFromEmail.
	ServerEmail string
	// EmailSubjectPrefix starts their subjects. It defaults to "[Foundry] ".
	EmailSubjectPrefix string

	// LogLevel ("debug", "info", "warn" or "error") and LogFormat ("text" or
	// "json") configure the default slog logger, a small form of Django's
	// LOGGING. Logger replaces it altogether. With all three empty the
	// process logger is left alone.
	LogLevel  string
	LogFormat string
	Logger    *slog.Logger

	// SessionCookieName defaults to "sessionid" and SessionCookieAge to the
	// manager's MaxAge (30 days).
	SessionCookieName   string
	SessionCookieAge    time.Duration
	SessionCookieDomain string
	SessionCookiePath   string
	// SessionCookieSameSite is "Lax" (default), "Strict" or "None".
	SessionCookieSameSite string
	// SessionExpireAtBrowserClose issues cookies without a lifetime.
	SessionExpireAtBrowserClose bool
	// SessionSaveEveryRequest renews the expiry on every request.
	SessionSaveEveryRequest bool

	// AuthenticationBackends lists registered backend names, tried in order.
	// An empty list selects foundry.auth.ModelBackend.
	AuthenticationBackends []string

	// SessionCookieSecure marks the session cookie Secure. It is independent
	// of Debug and should be true in production behind TLS.
	SessionCookieSecure bool

	// CSRFCookieSecure marks the CSRF cookie Secure.
	CSRFCookieSecure bool

	// CSRFTrustedOrigins lists extra origins (scheme://host, optionally with a
	// "*." wildcard) allowed to send unsafe requests.
	CSRFTrustedOrigins []string

	// LoginRateLimit is the number of failed login attempts per user/IP in
	// LoginRateWindow. Zero disables the limiter.
	LoginRateLimit int
	// LoginRateWindow bounds the login limiter window. Zero selects one
	// minute.
	LoginRateWindow time.Duration

	// PasswordResetRateLimit is the number of reset requests per email in the
	// window. Zero selects the default of 5; negative disables the limiter.
	PasswordResetRateLimit int
	// PasswordResetRateWindow bounds the reset limiter window. Zero selects one
	// hour.
	PasswordResetRateWindow time.Duration

	// Drain optionally shares a graceful shutdown controller with the serve
	// command and readiness handlers. When nil serve creates an internal one.
	Drain DrainController

	// CacheBackend selects "locmem", "file" or "database". The empty string
	// selects locmem.
	CacheBackend string

	// CachePrefix, CacheVersion, CacheTimeout and CacheMaxEntries configure
	// the cache. Version defaults to 1, timeout to five minutes and the size
	// is unlimited when zero.
	CachePrefix     string
	CacheVersion    int
	CacheTimeout    time.Duration
	CacheMaxEntries int

	// CacheLocation is the directory for the file cache and CacheTable is the
	// table for the database cache.
	CacheLocation string
	CacheTable    string

	// CacheServers lists memcached or redis addresses such as
	// "127.0.0.1:11211". Redis entries may also be URLs such as
	// "redis://:password@127.0.0.1:6379/1" or "rediss://...".
	CacheServers []string

	// Redis connection options for the redis cache backend. Explicit values
	// override credentials or TLS parsed from a CacheServers URL.
	CacheUsername     string
	CachePassword     string
	CacheDB           int
	CacheTLS          bool
	CachePoolSize     int
	CacheDialTimeout  time.Duration
	CacheReadTimeout  time.Duration
	CacheWriteTimeout time.Duration

	// Security middleware options.
	SecurityHSTSSeconds           int
	SecurityHSTSIncludeSubdomains bool
	SecurityHSTSPreload           bool
	SecuritySSLRedirect           bool
	SecuritySSLRedirectStatus     int
	SecuritySSLRedirectExempt     []string
	SecurityXFrameOptions         string
	SecurityReferrerPolicy        string
	SecurityContentSecurityPolicy string

	// RootHandler is the project's root HTTP handler, normally the URL router
	// built with foundry.Patterns. runserver mounts it.
	RootHandler http.Handler
}

// Normalize validates the settings and fills in defaults. It is called by
// Configure; calling it directly only mutates the receiver.
func (s *Settings) Normalize() error {
	if strings.TrimSpace(s.SecretKey) == "" {
		return errs.ImproperlyConfigured("SecretKey is required; generate one with at least 32 random characters")
	}
	if !s.Debug && len(s.SecretKey) < 32 {
		return errs.ImproperlyConfigured("SecretKey must be at least 32 characters long when Debug is false")
	}

	switch strings.ToLower(s.LogLevel) {
	case "", "debug", "info", "warn", "warning", "error":
	default:
		return errs.ImproperlyConfigured("LogLevel %q is not debug, info, warn or error", s.LogLevel)
	}
	switch strings.ToLower(s.MessageLevel) {
	case "", "debug", "info", "success", "warning", "error":
	default:
		return errs.ImproperlyConfigured("MessageLevel %q is not debug, info, success, warning or error", s.MessageLevel)
	}
	switch strings.ToLower(s.LogFormat) {
	case "", "text", "json":
	default:
		return errs.ImproperlyConfigured("LogFormat %q is not text or json", s.LogFormat)
	}
	switch strings.ToLower(s.SessionCookieSameSite) {
	case "", "lax", "strict":
	case "none":
		if !s.SessionCookieSecure {
			return errs.ImproperlyConfigured("SessionCookieSameSite None needs SessionCookieSecure")
		}
	default:
		return errs.ImproperlyConfigured("SessionCookieSameSite %q is not Lax, Strict or None", s.SessionCookieSameSite)
	}

	if len(s.Databases) == 0 {
		return errs.ImproperlyConfigured("at least one database is required, including one named \"default\"")
	}
	aliases := make([]string, 0, len(s.Databases))
	for alias := range s.Databases {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		db := s.Databases[alias]
		if err := db.Normalize(); err != nil {
			return fmt.Errorf("database %q: %w", alias, err)
		}
		s.Databases[alias] = db
	}
	if _, ok := s.Databases["default"]; !ok {
		return errs.ImproperlyConfigured("a database named \"default\" is required")
	}

	if err := s.normalizeApps(); err != nil {
		return err
	}

	for i, language := range s.Languages {
		if strings.TrimSpace(language.Code) == "" || strings.ContainsAny(language.Code, "/<> ") {
			return errs.ImproperlyConfigured("Languages[%d] has an invalid code %q", i, language.Code)
		}
	}

	for i, m := range s.Middleware {
		if m == nil {
			return errs.ImproperlyConfigured("Middleware[%d] is nil", i)
		}
	}

	if s.TimeZone == "" {
		s.TimeZone = "UTC"
	}
	if _, err := time.LoadLocation(s.TimeZone); err != nil {
		return errs.ImproperlyConfigured("invalid TimeZone %q: %v", s.TimeZone, err)
	}

	if s.LanguageCode == "" {
		s.LanguageCode = "en-us"
	}
	if s.PasswordResetRateLimit == 0 {
		s.PasswordResetRateLimit = 5
	}
	if s.PasswordResetRateWindow <= 0 {
		s.PasswordResetRateWindow = time.Hour
	}
	for index, name := range s.AuthenticationBackends {
		if strings.TrimSpace(name) == "" {
			return errs.ImproperlyConfigured("AuthenticationBackends[%d] is empty", index)
		}
	}
	if s.StaticURL == "" {
		s.StaticURL = "/static/"
	}
	if !strings.HasPrefix(s.StaticURL, "/") {
		s.StaticURL = "/" + s.StaticURL
	}
	if !strings.HasSuffix(s.StaticURL, "/") {
		s.StaticURL += "/"
	}
	if s.StaticRoot == "" {
		s.StaticRoot = "staticfiles"
	}
	if s.MediaRoot != "" || s.MediaURL != "" {
		if s.MediaRoot == "" {
			s.MediaRoot = "media"
		}
		if s.MediaURL == "" {
			s.MediaURL = "/media/"
		}
		if !strings.HasSuffix(s.MediaURL, "/") {
			s.MediaURL += "/"
		}
	}
	if s.DefaultAutoField == "" {
		s.DefaultAutoField = "BigAutoField"
	}
	if s.EmailBackend == "" {
		s.EmailBackend = "console"
	}
	s.EmailBackend = strings.ToLower(strings.TrimSpace(s.EmailBackend))
	if s.EmailPort == 0 {
		s.EmailPort = 25
	}
	if s.EmailPort < 1 || s.EmailPort > 65535 {
		return errs.ImproperlyConfigured("EmailPort %d is out of range", s.EmailPort)
	}
	if s.EmailTimeout <= 0 {
		s.EmailTimeout = 10 * time.Second
	}
	if s.DefaultFromEmail == "" {
		s.DefaultFromEmail = "webmaster@localhost"
	}
	if s.CacheBackend == "" {
		s.CacheBackend = "locmem"
	}
	s.CacheBackend = strings.ToLower(strings.TrimSpace(s.CacheBackend))
	if s.CacheVersion == 0 {
		s.CacheVersion = 1
	}
	if s.CacheTimeout <= 0 {
		s.CacheTimeout = 5 * time.Minute
	}
	if s.CacheLocation == "" {
		s.CacheLocation = "cache"
	}
	if s.CacheTable == "" {
		s.CacheTable = "foundry_cache"
	}
	if s.LoginRateLimit > 0 && s.LoginRateWindow <= 0 {
		s.LoginRateWindow = time.Minute
	}
	if s.Debug && len(s.AllowedHosts) == 0 {
		s.AllowedHosts = []string{"localhost", "127.0.0.1", "[::1]"}
	}

	return nil
}

func (s *Settings) normalizeApps() error {
	seen := make(map[string]struct{}, len(s.InstalledApps))
	for i, name := range s.InstalledApps {
		name = strings.TrimSpace(name)
		if name == "" {
			return errs.ImproperlyConfigured("InstalledApps[%d] is empty", i)
		}
		if _, dup := seen[name]; dup {
			return errs.ImproperlyConfigured("app %q is listed more than once in InstalledApps", name)
		}
		seen[name] = struct{}{}
		s.InstalledApps[i] = name

		if _, ok := apps.ByName(name); !ok {
			return errs.ImproperlyConfigured(
				"app %q is installed but not registered; import the package and register it from init",
				name)
		}
	}
	return nil
}

var current atomic.Pointer[Settings]

// Configure validates s, applies defaults to a copy and installs it as the
// active settings. It must be called before running any management command.
func Configure(s Settings) error {
	if err := s.Normalize(); err != nil {
		return err
	}
	current.Store(&s)
	configureLogging(&s)
	return nil
}

// Configured reports whether Configure has been called successfully.
func Configured() bool {
	return current.Load() != nil
}

// Lookup returns the active settings and whether they are configured.
func Lookup() (*Settings, bool) {
	s := current.Load()
	return s, s != nil
}

// Get returns the active settings. It panics with ErrImproperlyConfigured when
// settings were not installed, because that is a programming error in the
// program's entry point.
func Get() *Settings {
	s := current.Load()
	if s == nil {
		panic(errs.ImproperlyConfigured("settings are not configured; call foundry.Configure or foundry.Execute first"))
	}
	return s
}

// Override applies change to a copy of the active settings, installs it and
// returns the function that puts the previous settings back. Slices and maps
// held directly by Settings are copied first, so change may modify them. It
// serves tests (see testcase.OverrideSettings); values that components read
// when they were built are not affected.
func Override(change func(*Settings)) (restore func(), err error) {
	previous := current.Load()
	var next Settings
	if previous != nil {
		next = *previous
	}
	fields := reflect.ValueOf(&next).Elem()
	for i := range fields.NumField() {
		field := fields.Field(i)
		if !field.CanSet() {
			continue
		}
		switch {
		case field.Kind() == reflect.Slice && !field.IsNil():
			field.Set(reflect.AppendSlice(reflect.MakeSlice(field.Type(), 0, field.Len()), field))
		case field.Kind() == reflect.Map && !field.IsNil():
			clone := reflect.MakeMapWithSize(field.Type(), field.Len())
			for entries := field.MapRange(); entries.Next(); {
				clone.SetMapIndex(entries.Key(), entries.Value())
			}
			field.Set(clone)
		}
	}
	change(&next)
	// Without settings there is nothing to complete or validate them against.
	if previous == nil {
		current.Store(&next)
	} else if err := Configure(next); err != nil {
		return nil, err
	}
	return func() {
		current.Store(previous)
		if previous != nil {
			configureLogging(previous)
		}
	}, nil
}

// Reset clears the active settings. It exists for tests and must not be used
// by application code.
func Reset() {
	current.Store(nil)
}
