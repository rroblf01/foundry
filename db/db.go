// Package db defines the database interfaces shared by Foundry's backends.
//
// The interfaces are intentionally small: the ORM talks to a DB, which may be
// backed by the built-in PostgreSQL driver or by the built-in SQLite engine.
// Both speak the same small protocol: parameterised queries and transactions.
package db

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
)

// Querier runs SQL statements. Implementations are safe for concurrent use
// when they represent a pool; a transaction is bound to a single connection.
type Querier interface {
	// Query runs a statement that returns rows.
	Query(ctx context.Context, query string, args ...any) (Rows, error)

	// Exec runs a statement that does not return rows.
	Exec(ctx context.Context, query string, args ...any) (Result, error)
}

// Rows iterates over a result set. Callers must call Close when done.
type Rows interface {
	// Columns returns the column names in result order.
	Columns() []string

	// Next advances to the next row and reports whether one is available.
	Next() bool

	// Scan copies the current row into dest. Each destination must be a
	// non-nil pointer compatible with the column type.
	Scan(dest ...any) error

	// Err returns the error that stopped iteration, if any.
	Err() error

	// Close releases the result set.
	Close() error
}

// Result summarises the outcome of a statement.
type Result struct {
	// RowsAffected is the number of rows inserted, updated or deleted.
	RowsAffected int64

	// LastInsertID is the value generated for an auto-increment column, when
	// the backend supports it. PostgreSQL reports zero; use RETURNING instead.
	LastInsertID int64
}

// Tx is a database transaction. Commit or Rollback must be called exactly once.
type Tx interface {
	Querier

	// Commit makes the transaction's changes durable.
	Commit(ctx context.Context) error

	// Rollback discards the transaction's changes.
	Rollback(ctx context.Context) error

	// Dialect reports the SQL dialect used inside the transaction.
	Dialect() Dialect
}

// DB is a database handle: a connection pool plus a dialect.
type DB interface {
	Querier

	// Begin starts a transaction on a dedicated connection.
	Begin(ctx context.Context) (Tx, error)

	// Ping checks that the database is reachable.
	Ping(ctx context.Context) error

	// Close releases every pooled connection.
	Close() error

	// Dialect reports the SQL dialect of the backend.
	Dialect() Dialect
}

// Dialect describes how a backend spells SQL.
type Dialect interface {
	// Name is the engine name, for example "postgres" or "sqlite".
	Name() string

	// Placeholder renders the n-th (1-based) query parameter, for example
	// "$1" or "?".
	Placeholder(n int) string

	// QuoteIdent quotes an identifier such as a table or column name.
	QuoteIdent(name string) string

	// SupportsReturning reports whether INSERT/UPDATE/DELETE support the
	// RETURNING clause.
	SupportsReturning() bool

	// LikeOperator returns the LIKE operator for case-sensitive or
	// case-insensitive matches ("LIKE" or "ILIKE").
	LikeOperator(insensitive bool) string
}

// Error is a database error reported by the server. The Code field carries the
// SQLSTATE value, which lets callers distinguish constraint violations from
// other failures.
type Error struct {
	Severity   string
	Code       string
	Message    string
	Detail     string
	Hint       string
	Position   string
	Schema     string
	Table      string
	Column     string
	DataType   string
	Constraint string
}

// Error renders the message and the most useful fields.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("foundry: database error")
	if e.Code != "" {
		b.WriteString(" (")
		b.WriteString(e.Code)
		b.WriteString(")")
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if e.Detail != "" {
		b.WriteString("; detail: ")
		b.WriteString(e.Detail)
	}
	if e.Constraint != "" {
		b.WriteString("; constraint: ")
		b.WriteString(e.Constraint)
	}
	return b.String()
}

// Is maps SQLSTATE class 23 (integrity constraint violation) to
// errs.ErrIntegrity so callers can use errors.Is.
func (e *Error) Is(target error) bool {
	return target == errs.ErrIntegrity && strings.HasPrefix(e.Code, "23")
}
