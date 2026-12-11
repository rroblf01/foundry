package orm

import "context"

// Manager is the reusable base for custom model managers. Applications embed
// it and add domain methods:
//
//	type PostManager struct{ orm.Manager[Post] }
//	func (m PostManager) Published(ctx context.Context) ([]Post, error) {
//		return m.Filter("Published", true).All(ctx)
//	}
//	var Posts PostManager
type Manager[T any] struct{}

// Query returns the base queryset.
func (Manager[T]) Query() *QuerySet[T] { return Objects[T]() }

// Filter applies AND-ed conditions.
func (Manager[T]) Filter(pairs ...any) *QuerySet[T] { return Objects[T]().Filter(pairs...) }

// Exclude applies negated conditions.
func (Manager[T]) Exclude(pairs ...any) *QuerySet[T] { return Objects[T]().Exclude(pairs...) }

// OrderBy sets ordering.
func (Manager[T]) OrderBy(names ...string) *QuerySet[T] { return Objects[T]().OrderBy(names...) }

// Using selects a database alias.
func (Manager[T]) Using(alias string) *QuerySet[T] { return Objects[T]().Using(alias) }

// All returns every row.
func (Manager[T]) All(ctx context.Context) ([]T, error) { return Objects[T]().All(ctx) }

// Get returns one row by primary key.
func (Manager[T]) Get(ctx context.Context, id int64) (*T, error) {
	return Objects[T]().Get(ctx, "ID", id)
}

// Count returns the number of rows.
func (Manager[T]) Count(ctx context.Context) (int64, error) { return Objects[T]().Count(ctx) }

// Create inserts a model.
func (Manager[T]) Create(ctx context.Context, model *T) error { return Create(ctx, model) }
