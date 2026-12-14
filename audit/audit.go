// Package audit stores an append-only audit trail in the application
// database and provides HTTP middleware for mutating requests.
package audit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/web"
)

// Entry is one audit record.
type Entry struct {
	ID         int64
	ActorID    int64
	Actor      string
	Action     string
	ObjectType string
	ObjectID   string
	Changes    string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
}

// Filter selects audit entries.
type Filter struct {
	ActorID    int64
	Actor      string
	Action     string
	ObjectType string
	ObjectID   string
	Since      time.Time
	Until      time.Time
	Limit      int
	Offset     int
}

// Log persists entries in a database table.
type Log struct {
	DB    db.DB
	Table string
}

// NewLog returns an audit log. Install creates the table.
func NewLog(database db.DB) *Log { return &Log{DB: database, Table: "audit_log"} }

func (l *Log) table() string {
	if l.Table == "" {
		return "audit_log"
	}
	return l.Table
}

// Install creates the audit table and indexes.
func (l *Log) Install(ctx context.Context) error {
	if l == nil || l.DB == nil {
		return errors.New("audit: Log needs a DB")
	}
	dialect := l.DB.Dialect()
	table := dialect.QuoteIdent(l.table())
	idType := "INTEGER PRIMARY KEY AUTOINCREMENT"
	if strings.EqualFold(dialect.Name(), "postgres") {
		idType = "BIGSERIAL PRIMARY KEY"
	}
	statements := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			actor_id BIGINT NOT NULL DEFAULT 0,
			actor TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			object_type TEXT NOT NULL DEFAULT '',
			object_id TEXT NOT NULL DEFAULT '',
			changes TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`, table, idType),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s (created_at)`,
			dialect.QuoteIdent(l.table()+"_created"), table),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s (actor_id, created_at)`,
			dialect.QuoteIdent(l.table()+"_actor"), table),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s (object_type, object_id)`,
			dialect.QuoteIdent(l.table()+"_object"), table),
	}
	for _, statement := range statements {
		if _, err := l.DB.Exec(ctx, statement); err != nil {
			return fmt.Errorf("audit: install: %w", err)
		}
	}
	return nil
}

// Record appends an entry and returns its id.
func (l *Log) Record(ctx context.Context, entry Entry) (int64, error) {
	if l == nil || l.DB == nil {
		return 0, errors.New("audit: Log needs a DB")
	}
	if strings.TrimSpace(entry.Action) == "" {
		return 0, errors.New("audit: action is required")
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	dialect := l.DB.Dialect()
	args := []any{
		entry.ActorID, entry.Actor, entry.Action, entry.ObjectType, entry.ObjectID,
		entry.Changes, entry.IP, entry.UserAgent, entry.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	marks := make([]string, len(args))
	for i := range marks {
		marks[i] = dialect.Placeholder(i + 1)
	}
	insert := fmt.Sprintf(`INSERT INTO %s
		(actor_id, actor, action, object_type, object_id, changes, ip, user_agent, created_at)
		VALUES (%s)`, dialect.QuoteIdent(l.table()), strings.Join(marks, ", "))
	if dialect.SupportsReturning() {
		rows, err := l.DB.Query(ctx, insert+" RETURNING id", args...)
		if err != nil {
			return 0, fmt.Errorf("audit: record: %w", err)
		}
		defer rows.Close()
		if !rows.Next() {
			return 0, errors.New("audit: record returned no id")
		}
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("audit: record scan: %w", err)
		}
		return id, rows.Err()
	}
	result, err := l.DB.Exec(ctx, insert, args...)
	if err != nil {
		return 0, fmt.Errorf("audit: record: %w", err)
	}
	return result.LastInsertID, nil
}

// List returns entries matching filter, newest first.
func (l *Log) List(ctx context.Context, filter Filter) ([]Entry, error) {
	if l == nil || l.DB == nil {
		return nil, errors.New("audit: Log needs a DB")
	}
	dialect := l.DB.Dialect()
	conditions := []string{}
	args := []any{}
	add := func(value any, format string) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(format, dialect.Placeholder(len(args))))
	}
	if filter.ActorID != 0 {
		add(filter.ActorID, "actor_id = %s")
	}
	if filter.Actor != "" {
		add(filter.Actor, "actor = %s")
	}
	if filter.Action != "" {
		add(filter.Action, "action = %s")
	}
	if filter.ObjectType != "" {
		add(filter.ObjectType, "object_type = %s")
	}
	if filter.ObjectID != "" {
		add(filter.ObjectID, "object_id = %s")
	}
	if !filter.Since.IsZero() {
		add(filter.Since.UTC().Format(time.RFC3339Nano), "created_at >= %s")
	}
	if !filter.Until.IsZero() {
		add(filter.Until.UTC().Format(time.RFC3339Nano), "created_at < %s")
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	args = append(args, limit)
	limitMark := dialect.Placeholder(len(args))
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, offset)
	offsetMark := dialect.Placeholder(len(args))
	statement := fmt.Sprintf(`SELECT id, actor_id, actor, action, object_type, object_id, changes, ip, user_agent, created_at
		FROM %s%s ORDER BY created_at DESC, id DESC LIMIT %s OFFSET %s`,
		dialect.QuoteIdent(l.table()), where, limitMark, offsetMark)
	rows, err := l.DB.Query(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("audit: list: %w", err)
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var entry Entry
		var createdAt string
		if err := rows.Scan(&entry.ID, &entry.ActorID, &entry.Actor, &entry.Action,
			&entry.ObjectType, &entry.ObjectID, &entry.Changes, &entry.IP, &entry.UserAgent, &createdAt); err != nil {
			return nil, fmt.Errorf("audit: scan: %w", err)
		}
		entry.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		out = append(out, entry)
	}
	return out, rows.Err()
}

// MiddlewareOptions customises request auditing.
type MiddlewareOptions struct {
	// Actor returns the user id and label. It defaults to zero/empty.
	Actor func(*http.Request) (int64, string)
	// Action defaults to the HTTP method.
	Action func(*http.Request) string
	// Object defaults to the request path split into type/id.
	Object func(*http.Request) (string, string)
	// Skip ignores a request. GET, HEAD and OPTIONS are always skipped.
	Skip func(*http.Request) bool
	// OnError receives recording failures. Requests are never aborted.
	OnError func(error)
}

// Middleware records every mutating HTTP request after it completes.
func Middleware(log *Log, options MiddlewareOptions) web.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			if options.Skip != nil && options.Skip(r) {
				next.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
			entry := Entry{
				Action:    r.Method,
				IP:        remoteIP(r),
				UserAgent: r.UserAgent(),
			}
			if options.Action != nil {
				entry.Action = options.Action(r)
			}
			if options.Actor != nil {
				entry.ActorID, entry.Actor = options.Actor(r)
			}
			if options.Object != nil {
				entry.ObjectType, entry.ObjectID = options.Object(r)
			} else {
				entry.ObjectType, entry.ObjectID = splitPath(r.URL.Path)
			}
			if _, err := log.Record(r.Context(), entry); err != nil && options.OnError != nil {
				options.OnError(err)
			}
		})
	}
}

func splitPath(path string) (string, string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "", ""
	}
	objectType := parts[0]
	objectID := ""
	if len(parts) > 1 {
		objectID = parts[len(parts)-1]
	}
	return objectType, objectID
}

func remoteIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		return strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	host := r.RemoteAddr
	if index := strings.LastIndex(host, ":"); index > 0 {
		return host[:index]
	}
	return host
}
