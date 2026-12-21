package orm

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"sync"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// QueryOps is a non-generic facade over QuerySet, used by the shell and other
// reflective tools.
type QueryOps struct {
	FilterFunc  func(field string, value any) *QueryOps
	ExcludeFunc func(field string, value any) *QueryOps
	OrderByFunc func(name string) *QueryOps
	LimitFunc   func(limit int64) *QueryOps
	AllFunc     func(ctx context.Context) ([]any, error)
	FirstFunc   func(ctx context.Context) (any, error)
	GetFunc     func(ctx context.Context, id int64) (any, error)
	CountFunc   func(ctx context.Context) (int64, error)
	ExistsFunc  func(ctx context.Context) (bool, error)
	CreateFunc  func(ctx context.Context, values map[string]any) (any, error)
}

// Filter adds one condition.
func (q *QueryOps) Filter(field string, value any) *QueryOps {
	return q.FilterFunc(field, value)
}

// Exclude adds one negated condition.
func (q *QueryOps) Exclude(field string, value any) *QueryOps {
	return q.ExcludeFunc(field, value)
}

// OrderBy orders by one field (prefix with - for descending).
func (q *QueryOps) OrderBy(name string) *QueryOps { return q.OrderByFunc(name) }

// Limit caps the number of rows.
func (q *QueryOps) Limit(limit int64) *QueryOps { return q.LimitFunc(limit) }

// All returns every row.
func (q *QueryOps) All(ctx context.Context) ([]any, error) { return q.AllFunc(ctx) }

// First returns the first row.
func (q *QueryOps) First(ctx context.Context) (any, error) { return q.FirstFunc(ctx) }

// Get returns one row by primary key.
func (q *QueryOps) Get(ctx context.Context, id int64) (any, error) {
	return q.GetFunc(ctx, id)
}

// Count returns the number of matching rows.
func (q *QueryOps) Count(ctx context.Context) (int64, error) { return q.CountFunc(ctx) }

// Exists reports whether any row matches.
func (q *QueryOps) Exists(ctx context.Context) (bool, error) { return q.ExistsFunc(ctx) }

// Create inserts a row from Go field names to values.
func (q *QueryOps) Create(ctx context.Context, values map[string]any) (any, error) {
	return q.CreateFunc(ctx, values)
}

// Ops describes a registered model for reflective tools.
type Ops struct {
	Name       string
	Table      string
	AppLabel   string
	Schema     SchemaModel
	NaturalKey []string
	NewQuery   func() *QueryOps

	// NewModel returns a pointer to a fresh model value.
	NewModel func() any
}

var (
	opsMu     sync.RWMutex
	opsIndex  = make(map[string]*Ops)
	opsByType = make(map[reflect.Type]*Ops)
)

func opsKey(app, name string) string { return app + "." + name }

func registerOps[T any]() {
	t := reflect.TypeOf((*T)(nil)).Elem()
	meta, ok := lookupMeta(t)
	if !ok {
		return
	}
	key := opsKey(meta.AppLabel, meta.GoType.Name())
	ops := &Ops{
		Name:       meta.GoType.Name(),
		Table:      meta.Table,
		AppLabel:   meta.AppLabel,
		Schema:     schemaFromMeta(meta),
		NaturalKey: append([]string(nil), meta.NaturalKey...),
		NewQuery:   func() *QueryOps { return wrapQuery(Objects[T]()) },
		NewModel:   func() any { return new(T) },
	}
	opsMu.Lock()
	opsIndex[key] = ops
	opsByType[t] = ops
	opsMu.Unlock()
}

// Operations returns every model exposed for reflective access.
func Operations() []*Ops {
	opsMu.RLock()
	defer opsMu.RUnlock()
	out := make([]*Ops, 0, len(opsIndex))
	for _, ops := range opsIndex {
		out = append(out, ops)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AppLabel != out[j].AppLabel {
			return out[i].AppLabel < out[j].AppLabel
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// OperationFor finds a model by name, or by app_label.name when the short name
// is ambiguous.
func OperationFor(name string) (*Ops, bool) {
	opsMu.RLock()
	defer opsMu.RUnlock()
	if ops, ok := opsIndex[name]; ok {
		return ops, true
	}
	var found *Ops
	for _, ops := range opsIndex {
		if ops.Name == name {
			if found != nil {
				return nil, false
			}
			found = ops
		}
	}
	return found, found != nil
}

func wrapQuery[T any](qs *QuerySet[T]) *QueryOps {
	out := &QueryOps{}
	out.FilterFunc = func(field string, value any) *QueryOps {
		return wrapQuery(qs.Filter(field, value))
	}
	out.ExcludeFunc = func(field string, value any) *QueryOps {
		return wrapQuery(qs.Exclude(field, value))
	}
	out.OrderByFunc = func(name string) *QueryOps {
		return wrapQuery(qs.OrderBy(name))
	}
	out.LimitFunc = func(limit int64) *QueryOps {
		return wrapQuery(qs.Limit(limit))
	}
	out.AllFunc = func(ctx context.Context) ([]any, error) {
		items, err := qs.All(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]any, len(items))
		for i := range items {
			out[i] = &items[i]
		}
		return out, nil
	}
	out.FirstFunc = func(ctx context.Context) (any, error) {
		item, err := qs.First(ctx)
		if err != nil {
			return nil, err
		}
		return item, nil
	}
	out.GetFunc = func(ctx context.Context, id int64) (any, error) {
		if len(qs.meta.PK) != 1 {
			return nil, fmt.Errorf("orm: %s has a composite primary key", qs.meta.GoType.Name())
		}
		return qs.Get(ctx, qs.meta.PK[0].GoName, id)
	}
	out.CountFunc = func(ctx context.Context) (int64, error) {
		return qs.Count(ctx)
	}
	out.ExistsFunc = func(ctx context.Context) (bool, error) {
		return qs.Exists(ctx)
	}
	out.CreateFunc = func(ctx context.Context, values map[string]any) (any, error) {
		model := new(T)
		value := reflect.ValueOf(model).Elem()
		for name, raw := range values {
			field := value.FieldByName(name)
			if !field.IsValid() || !field.CanSet() {
				return nil, fmt.Errorf("orm: %s has no field %q", qs.meta.GoType.Name(), name)
			}
			if err := db.AssignOne(field.Addr().Interface(), raw); err != nil {
				return nil, err
			}
		}
		if err := qs.Create(ctx, model); err != nil {
			return nil, err
		}
		return model, nil
	}
	return out
}

func opsForType(t reflect.Type) *Ops {
	opsMu.RLock()
	defer opsMu.RUnlock()
	return opsByType[t]
}

// OpsFor returns the reflective operations descriptor for T.
func OpsFor[T any]() (*Ops, error) {
	t := reflect.TypeOf((*T)(nil)).Elem()
	if _, ok := lookupMeta(t); !ok {
		if err := TryRegister[T](); err != nil {
			return nil, err
		}
	}
	opsMu.RLock()
	defer opsMu.RUnlock()
	ops, ok := opsByType[t]
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: %s is not registered", t)
	}
	return ops, nil
}

func lookupTableMeta(ops *Ops) (*ModelMeta, bool) {
	if ops == nil || ops.NewModel == nil {
		return nil, false
	}
	model := ops.NewModel()
	if model == nil {
		return nil, false
	}
	typ := reflect.TypeOf(model)
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	meta, ok := lookupMeta(typ)
	return meta, ok
}
