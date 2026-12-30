package channels

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/redis"
)

// Presence tracks room membership with heartbeat/TTL semantics. Implementations
// are safe for concurrent use and suitable for capacity counters and peer
// discovery across instances.
type Presence interface {
	// Join adds or refreshes member in room for ttl.
	Join(ctx context.Context, room, member string, ttl time.Duration) error
	// Leave removes member from room.
	Leave(ctx context.Context, room, member string) error
	// Members returns live member IDs in room.
	Members(ctx context.Context, room string) ([]string, error)
	// Count returns the number of live members in room.
	Count(ctx context.Context, room string) (int, error)
	// CountPrefix returns the number of live members in rooms starting with
	// roomPrefix.
	CountPrefix(ctx context.Context, roomPrefix string) (int, error)
}

const defaultPresenceTTL = 30 * time.Second

func presenceTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return defaultPresenceTTL
	}
	return ttl
}

// InMemoryPresence is a process-local Presence implementation.
type InMemoryPresence struct {
	mu    sync.Mutex
	rooms map[string]map[string]time.Time
	Now   func() time.Time
}

// NewInMemoryPresence returns an empty in-memory presence registry.
func NewInMemoryPresence() *InMemoryPresence {
	return &InMemoryPresence{rooms: make(map[string]map[string]time.Time)}
}

func (p *InMemoryPresence) now() time.Time {
	if p != nil && p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *InMemoryPresence) cleanupLocked(now time.Time) {
	for room, members := range p.rooms {
		for member, expiry := range members {
			if !now.Before(expiry) {
				delete(members, member)
			}
		}
		if len(members) == 0 {
			delete(p.rooms, room)
		}
	}
}

// Join implements Presence.
func (p *InMemoryPresence) Join(_ context.Context, room, member string, ttl time.Duration) error {
	if strings.TrimSpace(room) == "" || strings.TrimSpace(member) == "" {
		return errors.New("channels: presence room and member are required")
	}
	now := p.now()
	expiry := now.Add(presenceTTL(ttl))
	p.mu.Lock()
	if p.rooms == nil {
		p.rooms = make(map[string]map[string]time.Time)
	}
	p.cleanupLocked(now)
	if p.rooms[room] == nil {
		p.rooms[room] = make(map[string]time.Time)
	}
	p.rooms[room][member] = expiry
	p.mu.Unlock()
	return nil
}

// Leave implements Presence.
func (p *InMemoryPresence) Leave(_ context.Context, room, member string) error {
	p.mu.Lock()
	if members := p.rooms[room]; members != nil {
		delete(members, member)
		if len(members) == 0 {
			delete(p.rooms, room)
		}
	}
	p.mu.Unlock()
	return nil
}

// Members implements Presence.
func (p *InMemoryPresence) Members(_ context.Context, room string) ([]string, error) {
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleanupLocked(now)
	var out []string
	for member := range p.rooms[room] {
		out = append(out, member)
	}
	sort.Strings(out)
	return out, nil
}

// Count implements Presence.
func (p *InMemoryPresence) Count(_ context.Context, room string) (int, error) {
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleanupLocked(now)
	return len(p.rooms[room]), nil
}

// CountPrefix implements Presence.
func (p *InMemoryPresence) CountPrefix(_ context.Context, roomPrefix string) (int, error) {
	now := p.now()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleanupLocked(now)
	total := 0
	for room, members := range p.rooms {
		if strings.HasPrefix(room, roomPrefix) {
			total += len(members)
		}
	}
	return total, nil
}

// RedisPresence stores room membership in Redis sorted sets scored by expiry
// time in Unix milliseconds.
type RedisPresence struct {
	Client *redis.Client
	Prefix string
	Now    func() time.Time
}

// NewRedisPresence returns a Redis-backed presence registry.
func NewRedisPresence(client *redis.Client) *RedisPresence {
	return &RedisPresence{Client: client}
}

func (p *RedisPresence) prefix() string {
	if p == nil || strings.TrimSpace(p.Prefix) == "" {
		return "foundry:presence"
	}
	return p.Prefix
}

func (p *RedisPresence) key(room string) string {
	return p.prefix() + ":" + room
}

func (p *RedisPresence) now() time.Time {
	if p != nil && p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Join implements Presence.
func (p *RedisPresence) Join(ctx context.Context, room, member string, ttl time.Duration) error {
	if p == nil || p.Client == nil {
		return errors.New("channels: RedisPresence needs a Redis Client")
	}
	if strings.TrimSpace(room) == "" || strings.TrimSpace(member) == "" {
		return errors.New("channels: presence room and member are required")
	}
	ttl = presenceTTL(ttl)
	now := p.now()
	expiry := now.Add(ttl).UnixMilli()
	key := p.key(room)
	_, err := redisPresenceJoinScript.Run(ctx, p.Client, []string{key}, expiry, member, ttl.Milliseconds()*2)
	return err
}

// The room key must outlive its longest-lived member, so its expiry is only
// ever extended.
var redisPresenceJoinScript = redis.NewScript(`redis.call("ZADD", KEYS[1], ARGV[1], ARGV[2])
if redis.call("PTTL", KEYS[1]) < tonumber(ARGV[3]) then
  redis.call("PEXPIRE", KEYS[1], ARGV[3])
end
return 1`)

// Leave implements Presence.
func (p *RedisPresence) Leave(ctx context.Context, room, member string) error {
	if p == nil || p.Client == nil {
		return errors.New("channels: RedisPresence needs a Redis Client")
	}
	_, err := p.Client.Do(ctx, "ZREM", p.key(room), member)
	return err
}

const redisPresenceCleanupScriptSource = `redis.call("ZREMRANGEBYSCORE", KEYS[1], "-inf", ARGV[1])
return redis.call("ZCARD", KEYS[1])`

var redisPresenceCleanupScript = redis.NewScript(redisPresenceCleanupScriptSource)

// Members implements Presence.
func (p *RedisPresence) Members(ctx context.Context, room string) ([]string, error) {
	if p == nil || p.Client == nil {
		return nil, errors.New("channels: RedisPresence needs a Redis Client")
	}
	key := p.key(room)
	now := strconv.FormatInt(p.now().UnixMilli(), 10)
	if _, err := redisPresenceCleanupScript.Run(ctx, p.Client, []string{key}, now); err != nil {
		return nil, err
	}
	reply, err := p.Client.Do(ctx, "ZRANGE", key, 0, -1)
	if err != nil {
		return nil, err
	}
	items, _ := reply.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		switch value := item.(type) {
		case []byte:
			out = append(out, string(value))
		case string:
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Count implements Presence.
func (p *RedisPresence) Count(ctx context.Context, room string) (int, error) {
	if p == nil || p.Client == nil {
		return 0, errors.New("channels: RedisPresence needs a Redis Client")
	}
	now := strconv.FormatInt(p.now().UnixMilli(), 10)
	reply, err := redisPresenceCleanupScript.Run(ctx, p.Client, []string{p.key(room)}, now)
	if err != nil {
		return 0, err
	}
	count, _ := reply.(int64)
	return int(count), nil
}

// CountPrefix implements Presence.
func (p *RedisPresence) CountPrefix(ctx context.Context, roomPrefix string) (int, error) {
	if p == nil || p.Client == nil {
		return 0, errors.New("channels: RedisPresence needs a Redis Client")
	}
	pattern := escapeRedisChannelGlob(p.prefix()+":"+roomPrefix) + "*"
	now := p.now().UnixMilli()
	var cursor uint64
	total := 0
	for {
		next, keys, err := p.Client.Scan(ctx, cursor, pattern, 200)
		if err != nil {
			return 0, err
		}
		for _, key := range keys {
			reply, err := redisPresenceCleanupScript.Run(ctx, p.Client, []string{key}, now)
			if err != nil {
				return 0, err
			}
			count, _ := reply.(int64)
			total += int(count)
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return total, nil
}

func presenceTime(t time.Time) string {
	return fmt.Sprintf("%020d", t.UTC().UnixMilli())
}

func escapeRedisChannelGlob(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch r {
		case '*', '?', '[', ']', '\\':
			builder.WriteByte('\\')
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// DBPresence is a SQL-backed Presence implementation compatible with
// PostgreSQL, MySQL and SQLite. Install creates its table.
type DBPresence struct {
	DB        db.DB
	Table     string
	Now       func() time.Time
	installMu sync.Mutex
	installed bool
}

// NewPostgresPresence returns a SQL-backed presence registry. Despite the
// name it accepts any Foundry db.DB implementation (PostgreSQL, MySQL or
// SQLite).
func NewPostgresPresence(connection db.DB) *DBPresence {
	return &DBPresence{DB: connection, Table: "foundry_channel_presence"}
}

func (p *DBPresence) table() string {
	if p == nil || strings.TrimSpace(p.Table) == "" {
		return "foundry_channel_presence"
	}
	return p.Table
}

func (p *DBPresence) now() time.Time {
	if p != nil && p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Install creates the presence table if it does not exist.
func (p *DBPresence) Install(ctx context.Context) error {
	if p == nil || p.DB == nil {
		return errors.New("channels: DBPresence needs a DB")
	}
	p.installMu.Lock()
	defer p.installMu.Unlock()
	if p.installed {
		return nil
	}
	dialect := p.DB.Dialect()
	table := dialect.QuoteIdent(p.table())
	roomType, memberType, expiryType := "TEXT", "TEXT", "TEXT"
	if strings.EqualFold(dialect.Name(), "mysql") {
		roomType, memberType, expiryType = "VARCHAR(191)", "VARCHAR(191)", "VARCHAR(32)"
	}
	statement := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		presence_room %s NOT NULL,
		presence_member %s NOT NULL,
		expires_at %s NOT NULL,
		PRIMARY KEY (presence_room, presence_member)
	)`, table, roomType, memberType, expiryType)
	if _, err := p.DB.Exec(ctx, statement); err != nil {
		return err
	}
	p.installed = true
	return nil
}

func (p *DBPresence) ensureInstalled(ctx context.Context) error {
	p.installMu.Lock()
	installed := p.installed
	p.installMu.Unlock()
	if installed {
		return nil
	}
	return p.Install(ctx)
}

func (p *DBPresence) placeholders(count int) []string {
	dialect := p.DB.Dialect()
	out := make([]string, count)
	for i := range out {
		out[i] = dialect.Placeholder(i + 1)
	}
	return out
}

// Join implements Presence.
func (p *DBPresence) Join(ctx context.Context, room, member string, ttl time.Duration) error {
	if p == nil || p.DB == nil {
		return errors.New("channels: DBPresence needs a DB")
	}
	if strings.TrimSpace(room) == "" || strings.TrimSpace(member) == "" {
		return errors.New("channels: presence room and member are required")
	}
	if err := p.ensureInstalled(ctx); err != nil {
		return err
	}
	dialect := p.DB.Dialect()
	table := dialect.QuoteIdent(p.table())
	expires := presenceTime(p.now().Add(presenceTTL(ttl)))
	update := fmt.Sprintf(`UPDATE %s SET expires_at = %s WHERE presence_room = %s AND presence_member = %s`,
		table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	result, err := p.DB.Exec(ctx, update, expires, room, member)
	if err != nil {
		return err
	}
	if result.RowsAffected > 0 {
		return nil
	}
	insert := fmt.Sprintf(`INSERT INTO %s (presence_room, presence_member, expires_at) VALUES (%s)`,
		table, p.placeholders(3)[0]+", "+p.placeholders(3)[1]+", "+p.placeholders(3)[2])
	if _, err := p.DB.Exec(ctx, insert, room, member, expires); err != nil {
		// Another instance inserted the same member concurrently; update it.
		if _, retryErr := p.DB.Exec(ctx, update, expires, room, member); retryErr != nil {
			return err
		}
	}
	return nil
}

// Leave implements Presence.
func (p *DBPresence) Leave(ctx context.Context, room, member string) error {
	if p == nil || p.DB == nil {
		return errors.New("channels: DBPresence needs a DB")
	}
	if err := p.ensureInstalled(ctx); err != nil {
		return err
	}
	table := p.DB.Dialect().QuoteIdent(p.table())
	placeholders := p.placeholders(2)
	_, err := p.DB.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE presence_room = %s AND presence_member = %s`,
		table, placeholders[0], placeholders[1]), room, member)
	return err
}

// Members implements Presence.
func (p *DBPresence) Members(ctx context.Context, room string) ([]string, error) {
	if p == nil || p.DB == nil {
		return nil, errors.New("channels: DBPresence needs a DB")
	}
	if err := p.ensureInstalled(ctx); err != nil {
		return nil, err
	}
	table := p.DB.Dialect().QuoteIdent(p.table())
	placeholders := p.placeholders(2)
	rows, err := p.DB.Query(ctx, fmt.Sprintf(`SELECT presence_member FROM %s WHERE presence_room = %s AND expires_at > %s ORDER BY presence_member`,
		table, placeholders[0], placeholders[1]), room, presenceTime(p.now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var member string
		if err := rows.Scan(&member); err != nil {
			return nil, err
		}
		out = append(out, member)
	}
	return out, rows.Err()
}

// Count implements Presence.
func (p *DBPresence) Count(ctx context.Context, room string) (int, error) {
	if p == nil || p.DB == nil {
		return 0, errors.New("channels: DBPresence needs a DB")
	}
	if err := p.ensureInstalled(ctx); err != nil {
		return 0, err
	}
	table := p.DB.Dialect().QuoteIdent(p.table())
	placeholders := p.placeholders(2)
	rows, err := p.DB.Query(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE presence_room = %s AND expires_at > %s`,
		table, placeholders[0], placeholders[1]), room, presenceTime(p.now()))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return int(count), rows.Err()
}

// CountPrefix implements Presence.
func (p *DBPresence) CountPrefix(ctx context.Context, roomPrefix string) (int, error) {
	if p == nil || p.DB == nil {
		return 0, errors.New("channels: DBPresence needs a DB")
	}
	if err := p.ensureInstalled(ctx); err != nil {
		return 0, err
	}
	table := p.DB.Dialect().QuoteIdent(p.table())
	placeholders := p.placeholders(2)
	// SUBSTR instead of LIKE: LIKE ignores case on SQLite and its escaping
	// differs between backends.
	rows, err := p.DB.Query(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE SUBSTR(presence_room, 1, %d) = %s AND expires_at > %s`,
		table, utf8.RuneCountInString(roomPrefix), placeholders[0], placeholders[1]), roomPrefix, presenceTime(p.now()))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return int(count), rows.Err()
}
