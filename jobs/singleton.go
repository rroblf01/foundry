package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/redis"
)

// ErrLeaseLost reports that a singleton lease expired or was renewed by
// another owner while work was running.
var ErrLeaseLost = errors.New("jobs: singleton lease lost")

// Lease is an acquired singleton lease. FencingToken strictly increases for a
// given name across acquisitions, even when the previous lease expired or was
// released.
type Lease struct {
	Name         string
	Owner        string
	FencingToken int64
	Expires      time.Time
}

// LeaseStore coordinates singleton leases across processes.
type LeaseStore interface {
	Acquire(ctx context.Context, name, owner string, ttl time.Duration) (Lease, bool, error)
	Renew(ctx context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error)
	Release(ctx context.Context, name, owner string, token int64) error
}

// Leader is a held singleton lease with a context cancelled when the lease is
// lost or the parent context ends.
type Leader struct {
	lease  Lease
	ctx    context.Context
	cancel context.CancelFunc
	lost   chan struct{}

	runner  *Singleton
	once    sync.Once
	mu      sync.Mutex
	lostErr error
	// released is set when Release starts; a renewal still in flight then
	// fails by design and must not be reported as a lost lease.
	released bool
}

// Lease returns the current lease metadata.
func (l *Leader) Lease() Lease {
	if l == nil {
		return Lease{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lease
}

// FencingToken returns the monotonic fencing token for this leadership term.
func (l *Leader) FencingToken() int64 { return l.Lease().FencingToken }

// Context returns a context cancelled when leadership is lost or the parent was
// cancelled. Handlers should stop work when it is done.
func (l *Leader) Context() context.Context { return l.ctx }

// Lost returns a channel closed when the lease is lost.
func (l *Leader) Lost() <-chan struct{} { return l.lost }

// Err returns ErrLeaseLost when leadership was lost, otherwise nil.
func (l *Leader) Err() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lostErr
}

// Release stops renewal and releases the lease. It is safe to call more than
// once.
func (l *Leader) Release() error {
	if l == nil {
		return nil
	}
	var err error
	l.once.Do(func() {
		l.mu.Lock()
		l.released = true
		l.mu.Unlock()
		l.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		lease := l.Lease()
		err = l.runner.Store.Release(ctx, lease.Name, lease.Owner, lease.FencingToken)
	})
	return err
}

// Singleton acquires and renews a named lease. Only one holder runs at a time
// across processes sharing Store.
type Singleton struct {
	Store LeaseStore
	Name  string
	// Owner identifies the caller. Empty generates a random owner per
	// Singleton.
	Owner string
	// TTL is the lease duration. Zero uses DefaultLease.
	TTL time.Duration
	// RenewInterval overrides the renewal cadence. Zero renews every third of
	// TTL.
	RenewInterval time.Duration
	// OnLost is called once if renewal fails or another owner takes over.
	OnLost func(error)
}

func (s *Singleton) ttl() time.Duration {
	if s != nil && s.TTL > 0 {
		return s.TTL
	}
	return DefaultLease
}

func (s *Singleton) owner() string {
	if s != nil && strings.TrimSpace(s.Owner) != "" {
		return s.Owner
	}
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("owner-%d", time.Now().UnixNano())
}

// WithName returns a copy of s configured for another lease name.
func (s *Singleton) WithName(name string) *Singleton {
	if s == nil {
		return &Singleton{Name: name}
	}
	copied := *s
	copied.Name = name
	return &copied
}

// Acquire obtains the lease and starts background renewal. It returns
// (nil, false, nil) when another owner holds an unexpired lease.
func (s *Singleton) Acquire(ctx context.Context) (*Leader, bool, error) {
	if s == nil || s.Store == nil {
		return nil, false, errors.New("jobs: Singleton needs a LeaseStore")
	}
	if strings.TrimSpace(s.Name) == "" {
		return nil, false, errors.New("jobs: singleton name is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	owner := s.owner()
	ttl := s.ttl()
	lease, acquired, err := s.Store.Acquire(ctx, s.Name, owner, ttl)
	if err != nil || !acquired {
		return nil, false, err
	}
	workCtx, cancel := context.WithCancel(ctx)
	leader := &Leader{
		lease:  lease,
		ctx:    workCtx,
		cancel: cancel,
		lost:   make(chan struct{}),
		runner: s,
	}
	s.startRenewal(leader, owner, ttl)
	return leader, true, nil
}

func (s *Singleton) startRenewal(leader *Leader, owner string, ttl time.Duration) {
	interval := s.RenewInterval
	if interval <= 0 {
		interval = ttl / 3
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-leader.ctx.Done():
				return
			case <-ticker.C:
				renewCtx, cancel := context.WithTimeout(context.Background(), interval)
				lease, ok, err := s.Store.Renew(renewCtx, s.Name, owner, leader.Lease().FencingToken, ttl)
				cancel()
				if err != nil || !ok {
					if err == nil {
						err = ErrLeaseLost
					}
					leader.markLost(err)
					return
				}
				leader.mu.Lock()
				leader.lease = lease
				leader.mu.Unlock()
			}
		}
	}()
}

func (l *Leader) markLost(err error) {
	l.mu.Lock()
	first := l.lostErr == nil && !l.released
	if first {
		l.lostErr = err
	}
	l.mu.Unlock()
	if !first {
		return
	}
	close(l.lost)
	l.cancel()
	if l.runner != nil && l.runner.OnLost != nil {
		l.runner.OnLost(err)
	}
}

// Run acquires the lease and calls fn with a leader context and fencing lease.
// It returns acquired=false without calling fn when another owner holds the
// lease. If leadership is lost while fn runs, the context is cancelled and
// ErrLeaseLost is returned.
func (s *Singleton) Run(ctx context.Context, fn func(ctx context.Context, lease Lease) error) (bool, error) {
	if fn == nil {
		return false, errors.New("jobs: singleton function is nil")
	}
	leader, acquired, err := s.Acquire(ctx)
	if err != nil || !acquired {
		return acquired, err
	}
	defer leader.Release()
	runErr := fn(leader.Context(), leader.Lease())
	releaseErr := leader.Release()
	if lost := leader.Err(); lost != nil {
		if errors.Is(lost, context.Canceled) && ctx.Err() != nil {
			if runErr != nil {
				return true, runErr
			}
			return true, ctx.Err()
		}
		return true, fmt.Errorf("%w: %v", ErrLeaseLost, lost)
	}
	if runErr != nil {
		return true, runErr
	}
	return true, releaseErr
}

func leaseTime(t time.Time) string {
	return fmt.Sprintf("%020d", t.UTC().UnixMilli())
}

// InMemoryLeaseStore is a process-local LeaseStore for tests and single-node
// deployments.
type InMemoryLeaseStore struct {
	mu     sync.Mutex
	leases map[string]inMemoryLease
	Now    func() time.Time
}

type inMemoryLease struct {
	owner   string
	token   int64
	expires time.Time
}

// NewInMemoryLeaseStore returns an empty in-memory lease store.
func NewInMemoryLeaseStore() *InMemoryLeaseStore {
	return &InMemoryLeaseStore{leases: make(map[string]inMemoryLease)}
}

func (s *InMemoryLeaseStore) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Acquire implements LeaseStore.
func (s *InMemoryLeaseStore) Acquire(_ context.Context, name, owner string, ttl time.Duration) (Lease, bool, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(owner) == "" {
		return Lease{}, false, errors.New("jobs: lease name and owner are required")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leases == nil {
		s.leases = make(map[string]inMemoryLease)
	}
	current := s.leases[name]
	if current.owner != "" && now.Before(current.expires) {
		return Lease{}, false, nil
	}
	current.owner = owner
	current.token++
	current.expires = now.Add(ttl)
	s.leases[name] = current
	return Lease{Name: name, Owner: owner, FencingToken: current.token, Expires: current.expires}, true, nil
}

// Renew implements LeaseStore.
func (s *InMemoryLeaseStore) Renew(_ context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[name]
	if !ok || current.owner != owner || current.token != token || !now.Before(current.expires) {
		return Lease{}, false, nil
	}
	current.expires = now.Add(ttl)
	s.leases[name] = current
	return Lease{Name: name, Owner: owner, FencingToken: current.token, Expires: current.expires}, true, nil
}

// Release implements LeaseStore.
func (s *InMemoryLeaseStore) Release(_ context.Context, name, owner string, token int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.leases[name]
	if ok && current.owner == owner && current.token == token {
		current.owner = ""
		current.expires = time.Time{}
		s.leases[name] = current
	}
	return nil
}

// DBLeaseStore stores singleton leases in a database table. It works on
// SQLite, PostgreSQL and MySQL and maintains monotonic fencing tokens.
type DBLeaseStore struct {
	DB    db.DB
	Table string
	Now   func() time.Time

	mu        sync.Mutex
	installed bool
}

// NewDBLeaseStore returns a database-backed lease store. Install creates the
// table lazily on first use.
func NewDBLeaseStore(connection db.DB) *DBLeaseStore {
	return &DBLeaseStore{DB: connection, Table: "foundry_singleton_leases"}
}

func (s *DBLeaseStore) table() string {
	if s == nil || strings.TrimSpace(s.Table) == "" {
		return "foundry_singleton_leases"
	}
	return s.Table
}

func (s *DBLeaseStore) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Install creates the lease table if it does not exist.
func (s *DBLeaseStore) Install(ctx context.Context) error {
	if s == nil || s.DB == nil {
		return errors.New("jobs: DBLeaseStore needs a DB")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.installed {
		return nil
	}
	dialect := s.DB.Dialect()
	table := dialect.QuoteIdent(s.table())
	tokenType := "INTEGER"
	if strings.EqualFold(dialect.Name(), "postgres") || strings.EqualFold(dialect.Name(), "mysql") {
		tokenType = "BIGINT"
	}
	statement := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		lease_name VARCHAR(255) PRIMARY KEY,
		owner VARCHAR(255) NOT NULL,
		token %s NOT NULL,
		expires_at VARCHAR(32) NOT NULL
	)`, table, tokenType)
	if _, err := s.DB.Exec(ctx, statement); err != nil {
		return fmt.Errorf("jobs: install singleton leases: %w", err)
	}
	s.installed = true
	return nil
}

// Acquire implements LeaseStore.
func (s *DBLeaseStore) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (Lease, bool, error) {
	if s == nil || s.DB == nil {
		return Lease{}, false, errors.New("jobs: DBLeaseStore needs a DB")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(owner) == "" {
		return Lease{}, false, errors.New("jobs: lease name and owner are required")
	}
	if err := s.Install(ctx); err != nil {
		return Lease{}, false, err
	}
	dialect := s.DB.Dialect()
	table := dialect.QuoteIdent(s.table())
	now := s.now()
	nowMs := leaseTime(now)
	expiresMs := leaseTime(now.Add(ttl))
	for attempt := 0; attempt < 8; attempt++ {
		update := fmt.Sprintf(`UPDATE %s SET token = token + 1, owner = %s, expires_at = %s
			WHERE lease_name = %s AND (owner = '' OR expires_at <= %s)`,
			table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3), dialect.Placeholder(4))
		result, err := s.DB.Exec(ctx, update, owner, expiresMs, name, nowMs)
		if err != nil {
			return Lease{}, false, fmt.Errorf("jobs: acquire lease: %w", err)
		}
		if result.RowsAffected > 0 {
			lease, err := s.load(ctx, name, owner)
			if err != nil {
				return Lease{}, false, err
			}
			return lease, true, nil
		}
		insert := fmt.Sprintf(`INSERT INTO %s (lease_name, owner, token, expires_at) VALUES (%s)`,
			table, placeholders(dialect, 1, 4))
		_, err = s.DB.Exec(ctx, insert, name, owner, int64(1), expiresMs)
		if err == nil {
			return Lease{Name: name, Owner: owner, FencingToken: 1, Expires: now.Add(ttl)}, true, nil
		}
		if !isDuplicateLeaseError(err) {
			return Lease{}, false, fmt.Errorf("jobs: acquire lease: %w", err)
		}
		// Another process inserted the row first; retry the conditional update.
	}
	return Lease{}, false, nil
}

func isDuplicateLeaseError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate") || strings.Contains(message, "unique") ||
		strings.Contains(message, "constraint")
}

func (s *DBLeaseStore) load(ctx context.Context, name, owner string) (Lease, error) {
	dialect := s.DB.Dialect()
	rows, err := s.DB.Query(ctx, fmt.Sprintf(`SELECT owner, token, expires_at FROM %s WHERE lease_name = %s`,
		dialect.QuoteIdent(s.table()), dialect.Placeholder(1)), name)
	if err != nil {
		return Lease{}, fmt.Errorf("jobs: load lease: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return Lease{}, errors.New("jobs: lease row disappeared")
	}
	var storedOwner string
	var token int64
	var expiresRaw string
	if err := rows.Scan(&storedOwner, &token, &expiresRaw); err != nil {
		return Lease{}, err
	}
	if storedOwner != owner {
		return Lease{}, errors.New("jobs: lease owner changed while reading")
	}
	expiresMs, _ := strconv.ParseInt(expiresRaw, 10, 64)
	return Lease{Name: name, Owner: storedOwner, FencingToken: token, Expires: time.UnixMilli(expiresMs)}, rows.Err()
}

// Renew implements LeaseStore.
func (s *DBLeaseStore) Renew(ctx context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error) {
	if s == nil || s.DB == nil {
		return Lease{}, false, errors.New("jobs: DBLeaseStore needs a DB")
	}
	if err := s.Install(ctx); err != nil {
		return Lease{}, false, err
	}
	dialect := s.DB.Dialect()
	now := s.now()
	expiresMs := leaseTime(now.Add(ttl))
	update := fmt.Sprintf(`UPDATE %s SET expires_at = %s WHERE lease_name = %s AND owner = %s AND token = %s AND expires_at > %s`,
		dialect.QuoteIdent(s.table()), dialect.Placeholder(1), dialect.Placeholder(2),
		dialect.Placeholder(3), dialect.Placeholder(4), dialect.Placeholder(5))
	result, err := s.DB.Exec(ctx, update, expiresMs, name, owner, token, leaseTime(now))
	if err != nil {
		return Lease{}, false, err
	}
	if result.RowsAffected == 0 {
		return Lease{}, false, nil
	}
	return Lease{Name: name, Owner: owner, FencingToken: token, Expires: now.Add(ttl)}, true, nil
}

// Release implements LeaseStore.
func (s *DBLeaseStore) Release(ctx context.Context, name, owner string, token int64) error {
	if s == nil || s.DB == nil {
		return errors.New("jobs: DBLeaseStore needs a DB")
	}
	if err := s.Install(ctx); err != nil {
		return err
	}
	dialect := s.DB.Dialect()
	statement := fmt.Sprintf(`UPDATE %s SET owner = '', expires_at = '00000000000000000000' WHERE lease_name = %s AND owner = %s AND token = %s`,
		dialect.QuoteIdent(s.table()), dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	_, err := s.DB.Exec(ctx, statement, name, owner, token)
	return err
}

// RedisLeaseStore stores singleton leases in Redis with PX expiry and a
// persistent per-name fencing counter.
type RedisLeaseStore struct {
	Client *redis.Client
	Prefix string
	Now    func() time.Time
}

// NewRedisLeaseStore returns a Redis-backed lease store.
func NewRedisLeaseStore(client *redis.Client) *RedisLeaseStore {
	return &RedisLeaseStore{Client: client}
}

func (s *RedisLeaseStore) key(name string) string {
	prefix := "foundry:singleton"
	if s != nil && strings.TrimSpace(s.Prefix) != "" {
		prefix = s.Prefix
	}
	return prefix + ":" + name
}

func (s *RedisLeaseStore) tokenKey(name string) string { return s.key(name) + ":token" }

func (s *RedisLeaseStore) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var redisAcquireLeaseScript = redis.NewScript(`local current = redis.call("GET", KEYS[1])
if current then
  local sep = string.find(current, ":", 1, true)
  return {0, tonumber(string.sub(current, sep + 1))}
end
local token = redis.call("INCR", KEYS[2])
redis.call("SET", KEYS[1], ARGV[1] .. ":" .. token, "PX", ARGV[2])
return {1, token}`)

var redisRenewLeaseScript = redis.NewScript(`local current = redis.call("GET", KEYS[1])
if current == ARGV[1] then
  redis.call("PEXPIRE", KEYS[1], ARGV[2])
  return 1
end
return 0`)

var redisReleaseLeaseScript = redis.NewScript(`local current = redis.call("GET", KEYS[1])
if current == ARGV[1] then
  redis.call("DEL", KEYS[1])
  return 1
end
return 0`)

// Acquire implements LeaseStore.
func (s *RedisLeaseStore) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (Lease, bool, error) {
	if s == nil || s.Client == nil {
		return Lease{}, false, errors.New("jobs: RedisLeaseStore needs a Client")
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(owner) == "" {
		return Lease{}, false, errors.New("jobs: lease name and owner are required")
	}
	now := s.now()
	reply, err := redisAcquireLeaseScript.Run(ctx, s.Client, []string{s.key(name), s.tokenKey(name)}, owner, ttl.Milliseconds())
	if err != nil {
		return Lease{}, false, err
	}
	status, token, ok := leaseScriptReply(reply)
	if !ok || status == 0 {
		return Lease{}, false, nil
	}
	return Lease{Name: name, Owner: owner, FencingToken: token, Expires: now.Add(ttl)}, true, nil
}

// Renew implements LeaseStore.
func (s *RedisLeaseStore) Renew(ctx context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error) {
	if s == nil || s.Client == nil {
		return Lease{}, false, errors.New("jobs: RedisLeaseStore needs a Client")
	}
	value := owner + ":" + strconv.FormatInt(token, 10)
	reply, err := redisRenewLeaseScript.Run(ctx, s.Client, []string{s.key(name)}, value, ttl.Milliseconds())
	if err != nil {
		return Lease{}, false, err
	}
	renewed, ok := reply.(int64)
	if !ok || renewed == 0 {
		return Lease{}, false, nil
	}
	return Lease{Name: name, Owner: owner, FencingToken: token, Expires: s.now().Add(ttl)}, true, nil
}

// Release implements LeaseStore.
func (s *RedisLeaseStore) Release(ctx context.Context, name, owner string, token int64) error {
	if s == nil || s.Client == nil {
		return errors.New("jobs: RedisLeaseStore needs a Client")
	}
	value := owner + ":" + strconv.FormatInt(token, 10)
	_, err := redisReleaseLeaseScript.Run(ctx, s.Client, []string{s.key(name)}, value)
	return err
}

func leaseScriptReply(reply any) (int64, int64, bool) {
	items, ok := reply.([]any)
	if !ok || len(items) != 2 {
		return 0, 0, false
	}
	status, okStatus := leaseInt(items[0])
	token, okToken := leaseInt(items[1])
	if !okStatus || !okToken {
		return 0, 0, false
	}
	return status, token, true
}

func leaseInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case []byte:
		parsed, err := strconv.ParseInt(string(typed), 10, 64)
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		return parsed, err == nil
	}
	return 0, false
}
