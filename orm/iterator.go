package orm

import "context"

// Iterator walks a materialised result set. Foundry currently buffers rows to
// keep scanning and relation loading consistent; the API mirrors Django's
// iterator so callers can migrate to streaming later without changing code.
type Iterator[T any] struct {
	items []T
	pos   int
	err   error
}

// Iterator returns an iterator over the queryset.
func (qs *QuerySet[T]) Iterator(ctx context.Context) (*Iterator[T], error) {
	items, err := qs.All(ctx)
	if err != nil {
		return &Iterator[T]{err: err}, err
	}
	return &Iterator[T]{items: items}, nil
}

// Next advances to the next row.
func (it *Iterator[T]) Next() bool {
	if it == nil || it.err != nil || it.pos >= len(it.items) {
		return false
	}
	it.pos++
	return true
}

// Value returns the current row.
func (it *Iterator[T]) Value() *T {
	if it == nil || it.pos == 0 || it.pos > len(it.items) {
		return nil
	}
	return &it.items[it.pos-1]
}

// Err returns the iteration error.
func (it *Iterator[T]) Err() error {
	if it == nil {
		return nil
	}
	return it.err
}

// Close releases the iterator.
func (it *Iterator[T]) Close() error {
	if it != nil {
		it.items = nil
		it.pos = 0
	}
	return nil
}
