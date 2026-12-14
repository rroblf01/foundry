// Package shell implements Foundry's interactive interpreter, a Django-style
// shell with the registered models preloaded.
package shell

import (
	"context"

	"github.com/rroblf01/foundry/v3/orm"
)

// Model is a preloaded model variable.
type Model struct {
	Name    string
	Objects *Query
}

// Query is a chainable queryset facade.
type Query struct {
	ops *orm.QueryOps
}

func wrapQuery(ops *orm.QueryOps) *Query { return &Query{ops: ops} }

// Filter adds a condition.
func (q *Query) Filter(field string, value any) *Query { return wrapQuery(q.ops.Filter(field, value)) }

// Exclude adds a negated condition.
func (q *Query) Exclude(field string, value any) *Query {
	return wrapQuery(q.ops.Exclude(field, value))
}

// OrderBy orders by one field.
func (q *Query) OrderBy(name string) *Query { return wrapQuery(q.ops.OrderBy(name)) }

// Limit caps the number of rows.
func (q *Query) Limit(limit int64) *Query { return wrapQuery(q.ops.Limit(limit)) }

// All returns every matching row.
func (q *Query) All() ([]any, error) {
	return q.ops.All(context.Background())
}

// First returns the first row.
func (q *Query) First() (any, error) {
	return q.ops.First(context.Background())
}

// Get returns a row by primary key.
func (q *Query) Get(id int64) (any, error) {
	return q.ops.Get(context.Background(), id)
}

// Count returns the number of matching rows.
func (q *Query) Count() (int64, error) {
	return q.ops.Count(context.Background())
}

// Exists reports whether a row matches.
func (q *Query) Exists() (bool, error) {
	return q.ops.Exists(context.Background())
}

// Create inserts a row from Go field names to values.
func (q *Query) Create(values map[string]any) (any, error) {
	return q.ops.Create(context.Background(), values)
}
