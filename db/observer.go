package db

import (
	"context"
	"fmt"
	"hash/fnv"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// QueryEvent describes one database operation or connection lifecycle event.
// SQL contains only a redacted shape: string and numeric literals and bind
// placeholders are replaced with "?", and argument values are never retained.
type QueryEvent struct {
	// Kind is "query", "exec", "select", "begin", "commit", "rollback",
	// "connect" or "close".
	Kind string `json:"kind"`
	// Time is when the operation started.
	Time time.Time `json:"time"`
	// Database is the ORM alias when known.
	Database string `json:"database,omitempty"`
	// Model and Table identify the target when known.
	Model string `json:"model,omitempty"`
	Table string `json:"table,omitempty"`
	// SQL is the redacted SQL shape.
	SQL string `json:"sql,omitempty"`
	// ArgCount and ArgsFingerprint describe arguments without retaining them.
	ArgCount        int    `json:"argCount,omitempty"`
	ArgsFingerprint uint64 `json:"argsFingerprint,omitempty"`
	// Duration is the total operation time (including row scanning for
	// queries when available).
	Duration time.Duration `json:"duration"`
	// RowsAffected is set for writes; Rows counts returned rows.
	RowsAffected int64 `json:"rowsAffected,omitempty"`
	Rows         int64 `json:"rows,omitempty"`
	// PoolWait is the time spent waiting for a pooled connection.
	PoolWait time.Duration `json:"poolWait"`
	// InTx reports whether the operation ran in a transaction.
	InTx bool `json:"inTx,omitempty"`
	// ConnectionID identifies a pooled connection for connect/close events.
	ConnectionID uint64 `json:"connectionId,omitempty"`
	// Error is the error text, empty on success. It contains no bound args.
	Error string `json:"error,omitempty"`
}

// Observer receives database events. It must be concurrency-safe and should
// avoid retaining values longer than necessary.
type Observer func(QueryEvent)

type observerBox struct {
	fn Observer
}

var globalObserver atomic.Pointer[observerBox]

// SetObserver installs a process-wide observer and returns a restore function.
// Passing nil disables it. The hook is nil by default, so disabled observation
// adds no per-query allocations.
func SetObserver(observer Observer) func() {
	previous := globalObserver.Swap(wrapObserver(observer))
	return func() {
		globalObserver.Store(previous)
	}
}

func wrapObserver(observer Observer) *observerBox {
	if observer == nil {
		return nil
	}
	return &observerBox{fn: observer}
}

// GlobalObserver returns the currently installed process-wide observer.
func GlobalObserver() Observer {
	if box := globalObserver.Load(); box != nil {
		return box.fn
	}
	return nil
}

type observerContextKey struct{}

// WithObserver attaches a request-scoped observer to ctx.
func WithObserver(ctx context.Context, observer Observer) context.Context {
	if observer == nil {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, observerContextKey{}, observer)
}

// ObserverFromContext returns the request-scoped observer, if any.
func ObserverFromContext(ctx context.Context) Observer {
	if ctx == nil {
		return nil
	}
	observer, _ := ctx.Value(observerContextKey{}).(Observer)
	return observer
}

// ObserverActive reports whether either a global or context observer is
// installed. Callers check this before doing expensive metadata work.
func ObserverActive(ctx context.Context) bool {
	return globalObserver.Load() != nil || ObserverFromContext(ctx) != nil
}

// GlobalObserverActive reports whether a process-wide observer is installed.
func GlobalObserverActive() bool {
	return globalObserver.Load() != nil
}

// Observe delivers event to the global and context-scoped observers.
func Observe(ctx context.Context, event QueryEvent) {
	box := globalObserver.Load()
	contextObserver := ObserverFromContext(ctx)
	if box == nil && contextObserver == nil {
		return
	}
	if box != nil {
		box.fn(event)
	}
	if contextObserver != nil {
		contextObserver(event)
	}
}

// ObserveGlobal delivers event only to the process-wide observer.
func ObserveGlobal(event QueryEvent) {
	if box := globalObserver.Load(); box != nil {
		box.fn(event)
	}
}

type queryTraceKey struct{}

// QueryTrace accumulates per-call pool timing for the active observer.
type QueryTrace struct {
	PoolWait time.Duration
}

// WithQueryTrace returns a context carrying a mutable trace.
func WithQueryTrace(ctx context.Context) (context.Context, *QueryTrace) {
	trace := &QueryTrace{}
	return context.WithValue(ctx, queryTraceKey{}, trace), trace
}

// RecordPoolWait adds a wait duration to the trace attached to ctx, if any.
func RecordPoolWait(ctx context.Context, wait time.Duration) {
	if ctx == nil || wait <= 0 {
		return
	}
	trace, _ := ctx.Value(queryTraceKey{}).(*QueryTrace)
	if trace != nil {
		trace.PoolWait += wait
	}
}

var tablePattern = regexp.MustCompile(`(?i)\b(?:from|into|update|join)\s+["` + "`" + `]?([a-zA-Z_][a-zA-Z0-9_$]*)`)

// ExtractTable returns the first table referenced by sql, if it can be
// determined from common SELECT/INSERT/UPDATE/DELETE shapes.
func ExtractTable(sql string) string {
	match := tablePattern.FindStringSubmatch(sql)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

// RedactSQL returns a normalized SQL shape with literals and bind markers
// replaced by "?". It preserves identifiers, keywords and punctuation so
// repeated shapes can be grouped for N+1 detection without keeping values.
func RedactSQL(sql string) string {
	var out strings.Builder
	out.Grow(len(sql) + 8)
	var last byte
	writeByte := func(b byte) {
		out.WriteByte(b)
		last = b
	}
	writeSpace := func() {
		if out.Len() > 0 && last != ' ' && last != '(' && last != ',' {
			writeByte(' ')
		}
	}
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == '\'':
			// Single-quoted string literal.
			i++
			for i < len(sql) {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				if sql[i] == '\\' && i+1 < len(sql) {
					i += 2
					continue
				}
				i++
			}
			writeByte('?')
		case c == '$':
			// Bind placeholder ($1) or dollar-quoted string.
			j := i + 1
			for j < len(sql) && sql[j] >= '0' && sql[j] <= '9' {
				j++
			}
			if j > i+1 {
				writeByte('?')
				i = j
				continue
			}
			// Dollar-quoted string $tag$...$tag$.
			tagEnd := i + 1
			for tagEnd < len(sql) && (isIdentChar(sql[tagEnd]) || sql[tagEnd] == '$') {
				if sql[tagEnd] == '$' {
					break
				}
				tagEnd++
			}
			if tagEnd < len(sql) && sql[tagEnd] == '$' {
				tag := sql[i : tagEnd+1]
				if end := strings.Index(sql[tagEnd+1:], tag); end >= 0 {
					i = tagEnd + 1 + end + len(tag)
					writeByte('?')
					continue
				}
			}
			writeByte(c)
			i++
		case c == '"' || c == '`':
			// Quoted identifier: preserve contents for shape readability.
			quote := c
			writeByte(c)
			i++
			for i < len(sql) {
				writeByte(sql[i])
				if sql[i] == quote {
					if i+1 < len(sql) && sql[i+1] == quote {
						writeByte(sql[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
			writeSpace()
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			i += 2
			for i+1 < len(sql) && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			if i+1 < len(sql) {
				i += 2
			}
			writeSpace()
		case c == '?':
			writeByte('?')
			i++
		case (c >= '0' && c <= '9') && (i == 0 || !isIdentChar(sql[i-1])):
			// Numeric literal, including optional decimal/exponent.
			i++
			for i < len(sql) && ((sql[i] >= '0' && sql[i] <= '9') || sql[i] == '.' ||
				sql[i] == 'e' || sql[i] == 'E' || ((sql[i] == '+' || sql[i] == '-') && (sql[i-1] == 'e' || sql[i-1] == 'E'))) {
				i++
			}
			writeByte('?')
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			writeSpace()
			i++
		default:
			writeByte(c)
			i++
		}
	}
	shape := strings.TrimSpace(out.String())
	const limit = 1024
	if len(shape) > limit {
		shape = shape[:limit-3] + "..."
	}
	return shape
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

// FingerprintArgs hashes argument values into a compact non-reversible key.
// Callers must still treat it as internal diagnostics rather than a metric
// label.
func FingerprintArgs(args []any) uint64 {
	if len(args) == 0 {
		return 0
	}
	hash := fnv.New64a()
	for _, arg := range args {
		fmt.Fprintf(hash, "%T:%v\x00", arg, arg)
	}
	return hash.Sum64()
}
