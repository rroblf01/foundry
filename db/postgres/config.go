package postgres

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config holds the connection settings of the built-in PostgreSQL driver.
type Config struct {
	// Host and Port locate the server. They default to 127.0.0.1:5432.
	Host string
	Port int

	// User and Password authenticate the connection.
	User     string
	Password string

	// Database is the database name.
	Database string

	// SSLMode is one of disable, allow, prefer, require, verify-ca or
	// verify-full. It defaults to prefer, like libpq.
	SSLMode string

	// ApplicationName is reported to the server in pg_stat_activity.
	ApplicationName string

	// Options are extra startup parameters sent to the server.
	Options map[string]string

	// ConnectTimeout bounds the initial TCP and TLS handshake.
	ConnectTimeout time.Duration

	// MaxOpenConns and MaxIdleConns size the connection pool.
	MaxOpenConns int
	MaxIdleConns int

	// ConnMaxLifetime is the maximum age of a pooled connection.
	ConnMaxLifetime time.Duration

	// StatementCacheSize is the number of prepared statements cached per
	// connection. Zero uses the default; a negative value disables caching.
	StatementCacheSize int

	// PreparedStatements selects named prepared-statement caching: "named"
	// (default), "unnamed" or "disabled". Unnamed/disabled modes are suitable
	// for PgBouncer transaction pooling where named statements collide across
	// transactions.
	PreparedStatements string

	// AcquireTimeout bounds waiting for a pool connection. Zero uses the
	// request context deadline. Exceeding it returns ErrPoolTimeout.
	AcquireTimeout time.Duration
	// MaxWaiting bounds concurrent callers waiting for a connection. Zero is
	// unlimited. Exceeding it fails fast with ErrPoolSaturated.
	MaxWaiting int
	// IdleTimeout closes idle pooled connections older than this duration.
	// Zero disables the idle reaper.
	IdleTimeout time.Duration

	// TypeDecoders maps PostgreSQL type names to custom decoders. They run
	// before the built-in decoders, so applications can support extension
	// types without changing Foundry.
	TypeDecoders map[string]TypeDecoder
}

// TypeDecoder converts the PostgreSQL text representation of a value into a
// Go value.
type TypeDecoder func(raw []byte) (any, error)

// Defaults used by Normalize.
const (
	defaultHost           = "127.0.0.1"
	defaultPort           = 5432
	defaultSSLMode        = "prefer"
	defaultApplication    = "foundry"
	defaultConnectTimeout = 5 * time.Second
	defaultMaxOpen        = 10
	defaultMaxIdle        = 5
	defaultStatementCache = 64
)

// Normalize validates the configuration and fills in defaults.
func (c *Config) Normalize() error {
	if c.Host == "" {
		c.Host = defaultHost
	}
	if c.Port == 0 {
		c.Port = defaultPort
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("postgres: port %d is out of range", c.Port)
	}
	if c.User == "" {
		return fmt.Errorf("postgres: user is required")
	}
	if c.Database == "" {
		return fmt.Errorf("postgres: database name is required")
	}
	switch c.SSLMode {
	case "":
		c.SSLMode = defaultSSLMode
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return fmt.Errorf("postgres: unsupported sslmode %q", c.SSLMode)
	}
	if c.ApplicationName == "" {
		c.ApplicationName = defaultApplication
	}
	if c.ConnectTimeout == 0 {
		c.ConnectTimeout = defaultConnectTimeout
	}
	if c.MaxOpenConns == 0 {
		c.MaxOpenConns = defaultMaxOpen
	}
	if c.MaxIdleConns == 0 {
		c.MaxIdleConns = defaultMaxIdle
	}
	if c.MaxOpenConns > 0 && c.MaxIdleConns > c.MaxOpenConns {
		c.MaxIdleConns = c.MaxOpenConns
	}
	if c.StatementCacheSize == 0 {
		c.StatementCacheSize = defaultStatementCache
	}
	if c.StatementCacheSize < 0 {
		c.StatementCacheSize = -1
	}
	switch strings.ToLower(strings.TrimSpace(c.PreparedStatements)) {
	case "", "named":
		c.PreparedStatements = "named"
	case "unnamed", "disabled", "pgbouncer":
		c.PreparedStatements = "unnamed"
	default:
		return fmt.Errorf("postgres: unsupported prepared_statements %q", c.PreparedStatements)
	}
	if c.MaxWaiting < 0 {
		return fmt.Errorf("postgres: MaxWaiting cannot be negative")
	}
	return nil
}

func parseDSNDuration(value string) (time.Duration, error) {
	if duration, err := time.ParseDuration(value); err == nil {
		return duration, nil
	}
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// ParseDSN parses a PostgreSQL connection string. Both URL form
// ("postgres://user:pass@host:5432/db?sslmode=disable") and libpq keyword form
// ("host=localhost user=postgres dbname=app") are accepted.
func ParseDSN(dsn string) (Config, error) {
	cfg := Config{Options: make(map[string]string)}
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return cfg, fmt.Errorf("postgres: empty DSN")
	}

	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return cfg, fmt.Errorf("postgres: invalid DSN: %w", err)
		}
		if u.User != nil {
			cfg.User = u.User.Username()
			if password, ok := u.User.Password(); ok {
				cfg.Password = password
			}
		}
		cfg.Host = u.Hostname()
		if port := u.Port(); port != "" {
			p, err := strconv.Atoi(port)
			if err != nil {
				return cfg, fmt.Errorf("postgres: invalid port %q", port)
			}
			cfg.Port = p
		}
		cfg.Database = strings.TrimPrefix(u.Path, "/")
		if err := cfg.applyQuery(u.Query()); err != nil {
			return cfg, err
		}
	} else {
		values, err := parseKeywordDSN(dsn)
		if err != nil {
			return cfg, err
		}
		for key, value := range values {
			if err := cfg.applyParam(key, value); err != nil {
				return cfg, err
			}
		}
	}
	if err := cfg.Normalize(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c *Config) applyQuery(query url.Values) error {
	for key, values := range query {
		for _, value := range values {
			if err := c.applyParam(key, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Config) applyParam(key, value string) error {
	switch key {
	case "host":
		c.Host = value
	case "port":
		port, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("postgres: invalid port %q", value)
		}
		c.Port = port
	case "user":
		c.User = value
	case "password":
		c.Password = value
	case "dbname", "database":
		c.Database = value
	case "sslmode":
		c.SSLMode = value
	case "application_name":
		c.ApplicationName = value
	case "connect_timeout":
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("postgres: invalid connect_timeout %q", value)
		}
		c.ConnectTimeout = time.Duration(seconds) * time.Second
	case "pool_max_conns":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return fmt.Errorf("postgres: invalid pool_max_conns %q", value)
		}
		c.MaxOpenConns = n
	case "statement_cache_size":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("postgres: invalid statement_cache_size %q", value)
		}
		c.StatementCacheSize = n
		if n == 0 {
			c.StatementCacheSize = -1
		}
	case "pool_max_idle":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("postgres: invalid pool_max_idle %q", value)
		}
		c.MaxIdleConns = n
	case "prepared_statements":
		c.PreparedStatements = value
	case "acquire_timeout":
		duration, err := parseDSNDuration(value)
		if err != nil || duration < 0 {
			return fmt.Errorf("postgres: invalid acquire_timeout %q", value)
		}
		c.AcquireTimeout = duration
	case "max_waiting":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("postgres: invalid max_waiting %q", value)
		}
		c.MaxWaiting = n
	case "idle_timeout":
		duration, err := parseDSNDuration(value)
		if err != nil || duration < 0 {
			return fmt.Errorf("postgres: invalid idle_timeout %q", value)
		}
		c.IdleTimeout = duration
	default:
		if c.Options == nil {
			c.Options = make(map[string]string)
		}
		c.Options[key] = value
	}
	return nil
}

// parseKeywordDSN parses libpq's "key=value key='value with spaces'" syntax.
func parseKeywordDSN(dsn string) (map[string]string, error) {
	values := make(map[string]string)
	runes := []rune(dsn)
	i := 0
	for i < len(runes) {
		for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t' || runes[i] == '\n') {
			i++
		}
		if i >= len(runes) {
			break
		}
		start := i
		for i < len(runes) && runes[i] != '=' && runes[i] != ' ' && runes[i] != '\t' {
			i++
		}
		if i >= len(runes) || runes[i] != '=' {
			return nil, fmt.Errorf("postgres: malformed DSN near %q", string(runes[start:]))
		}
		key := string(runes[start:i])
		i++ // skip '='
		if i < len(runes) && runes[i] == '\'' {
			i++
			var b strings.Builder
			for i < len(runes) && runes[i] != '\'' {
				if runes[i] == '\\' && i+1 < len(runes) {
					i++
				}
				b.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("postgres: unterminated quoted value in DSN")
			}
			i++ // closing quote
			values[key] = b.String()
			continue
		}
		start = i
		for i < len(runes) && runes[i] != ' ' && runes[i] != '\t' && runes[i] != '\n' {
			i++
		}
		values[key] = string(runes[start:i])
	}
	return values, nil
}

// address returns the host:port pair used for dialing.
func (c Config) address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
