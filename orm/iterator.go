package orm

import (
	"context"
	"errors"
)

// ErrStopIteration can be returned by a ForEach callback to stop early
// without treating the stop as an error.
var ErrStopIteration = errors.New("foundry: stop iteration")

// Iterator streams a queryset in chunks instead of materialising every row.
type Iterator[T any] struct {
	ctx    context.Context
	base   *QuerySet[T]
	chunk  int
	offset int64
	items  []T
	pos    int
	done   bool
	err    error
}

// Iterator returns a chunked iterator. chunkSize defaults to 2000. Without an
// explicit ordering, rows are ordered by primary key so chunks do not overlap.
func (qs *QuerySet[T]) Iterator(ctx context.Context, chunkSize ...int) (*Iterator[T], error) {
	if ctx == nil {
		ctx = context.Background()
	}
	size := 2000
	if len(chunkSize) > 0 && chunkSize[0] > 0 {
		size = chunkSize[0]
	}
	if qs == nil {
		err := errors.New("foundry: Iterator on nil queryset")
		return &Iterator[T]{err: err}, err
	}
	base := qs.Clone()
	if base.err != nil {
		return &Iterator[T]{err: base.err}, base.err
	}
	if !base.orderingSet && len(base.ordering) == 0 && len(base.meta.PK) > 0 {
		base = base.OrderBy(base.meta.PK[0].GoName)
	}
	iterator := &Iterator[T]{ctx: ctx, base: base, chunk: size}
	if err := iterator.load(); err != nil {
		return iterator, err
	}
	return iterator, nil
}

// Next advances to the next row, fetching another chunk when needed.
func (it *Iterator[T]) Next() bool {
	if it == nil || it.err != nil {
		return false
	}
	if it.pos < len(it.items) {
		it.pos++
		return true
	}
	if it.done {
		return false
	}
	if err := it.load(); err != nil {
		it.err = err
		return false
	}
	if it.pos < len(it.items) {
		it.pos++
		return true
	}
	return false
}

// Value returns the current row. It is valid after Next returns true.
func (it *Iterator[T]) Value() *T {
	if it == nil || it.pos == 0 || it.pos > len(it.items) {
		return nil
	}
	return &it.items[it.pos-1]
}

// Item returns the current row by value.
func (it *Iterator[T]) Item() T {
	if value := it.Value(); value != nil {
		return *value
	}
	var zero T
	return zero
}

// Err returns the first iteration error.
func (it *Iterator[T]) Err() error {
	if it == nil {
		return nil
	}
	return it.err
}

// Close releases the iterator. It is safe to call multiple times.
func (it *Iterator[T]) Close() error {
	if it != nil {
		it.done = true
		it.items = nil
		it.pos = 0
	}
	return nil
}

func (it *Iterator[T]) load() error {
	if it.done || it.err != nil {
		return it.err
	}
	items, err := it.base.Clone().Limit(int64(it.chunk)).Offset(it.offset).All(it.ctx)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		it.done = true
		it.items = nil
		it.pos = 0
		return nil
	}
	it.offset += int64(len(items))
	it.items = items
	it.pos = 0
	if len(items) < it.chunk {
		it.done = true
	}
	return nil
}

// ForEach calls fn for every remaining row in the current chunked iterator.
// Returning ErrStopIteration stops iteration and returns nil; any other error
// is returned immediately.
func (it *Iterator[T]) ForEach(fn func(*T) error) error {
	if fn == nil {
		return errors.New("foundry: ForEach callback is nil")
	}
	for it.Next() {
		if err := fn(it.Value()); err != nil {
			if errors.Is(err, ErrStopIteration) {
				return nil
			}
			return err
		}
	}
	return it.Err()
}

// ForEach streams matching rows in bounded chunks and calls fn for each one.
// It avoids materialising the whole result set, which keeps peak memory low
// for reports and exports.
func (qs *QuerySet[T]) ForEach(ctx context.Context, fn func(*T) error, chunkSize ...int) error {
	it, err := qs.Iterator(ctx, chunkSize...)
	if err != nil {
		return err
	}
	defer it.Close()
	return it.ForEach(fn)
}
