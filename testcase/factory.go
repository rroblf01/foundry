package testcase

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/orm"
)

// Factory builds and creates test models with a monotonically increasing
// sequence. Defaults and overrides receive the sequence number, which makes
// unique fields easy to populate.
type Factory[T any] struct {
	t        testing.TB
	defaults []func(*T, int)
	mu       sync.Mutex
	next     int
}

// NewFactory returns a factory. Defaults run before per-call overrides.
func NewFactory[T any](t testing.TB, defaults ...func(*T, int)) *Factory[T] {
	return &Factory[T]{t: t, defaults: append([]func(*T, int){}, defaults...)}
}

// Build constructs a model without saving it.
func (f *Factory[T]) Build(overrides ...func(*T)) *T {
	if f == nil {
		panic("testcase: nil Factory")
	}
	f.mu.Lock()
	f.next++
	sequence := f.next
	f.mu.Unlock()
	item := new(T)
	for _, apply := range f.defaults {
		if apply != nil {
			apply(item, sequence)
		}
	}
	for _, apply := range overrides {
		if apply != nil {
			apply(item)
		}
	}
	return item
}

// Create builds a model and saves it, failing the test on error.
func (f *Factory[T]) Create(ctx context.Context, overrides ...func(*T)) *T {
	if f == nil || f.t == nil {
		panic("testcase: nil Factory or testing.TB")
	}
	f.t.Helper()
	item := f.Build(overrides...)
	if err := orm.Create(ctx, item); err != nil {
		f.t.Fatalf("testcase: factory create: %v", err)
	}
	return item
}

// CreateMany builds and saves count models.
func (f *Factory[T]) CreateMany(ctx context.Context, count int, overrides ...func(*T)) []*T {
	if count < 0 {
		count = 0
	}
	items := make([]*T, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, f.Create(ctx, overrides...))
	}
	return items
}

// Reset restarts the sequence.
func (f *Factory[T]) Reset() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.next = 0
	f.mu.Unlock()
}

// Set assigns a model field by Go field name. It is useful inside overrides
// for fields whose type makes a typed literal verbose.
func Set[T any](object *T, field string, value any) error {
	if object == nil {
		return fmt.Errorf("testcase: Set needs a non-nil object")
	}
	target := reflect.ValueOf(object).Elem()
	fieldValue := target.FieldByName(field)
	if !fieldValue.IsValid() {
		return fmt.Errorf("testcase: %T has no field %q", *object, field)
	}
	if !fieldValue.CanAddr() || !fieldValue.CanSet() {
		return fmt.Errorf("testcase: field %q is not settable", field)
	}
	return db.AssignOne(fieldValue.Addr().Interface(), value)
}
