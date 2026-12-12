package orm

import (
	"context"
	"fmt"
	"reflect"
)

// InBulkBy loads models by primary key for any comparable key type. It is the
// generic counterpart of InBulk, which is limited to int64 keys.
//
// InBulkBy supports single-column primary keys. Use InBulkKeys for composite
// keys.
func InBulkBy[T any, K comparable](ctx context.Context, keys []K) (map[K]*T, error) {
	qs := Objects[T]()
	out := make(map[K]*T, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	if len(qs.meta.PK) == 0 {
		return nil, fmt.Errorf("foundry: %s has no primary key", qs.meta.GoType.Name())
	}
	if len(qs.meta.PK) != 1 {
		return nil, fmt.Errorf("foundry: %s has a composite primary key; use InBulkKeys",
			qs.meta.GoType.Name())
	}
	if *new(K) == *new(K) {
		// keep the compiler from rejecting K when it is an interface; this is a
		// no-op at runtime.
	}
	values := make([]any, len(keys))
	for i, key := range keys {
		values[i] = key
	}
	items, err := qs.Filter(qs.meta.PK[0].GoName+"__in", values).All(ctx)
	if err != nil {
		return nil, err
	}
	target := reflect.TypeOf(*new(K))
	for i := range items {
		raw := qs.meta.pkValues(reflect.ValueOf(&items[i]).Elem())
		if len(raw) != 1 {
			return nil, fmt.Errorf("foundry: %s has no single primary key value",
				qs.meta.GoType.Name())
		}
		key, err := convertKey[K](raw[0], target)
		if err != nil {
			return nil, fmt.Errorf("foundry: %s primary key: %w", qs.meta.GoType.Name(), err)
		}
		out[key] = &items[i]
	}
	return out, nil
}

func convertKey[K comparable](raw any, target reflect.Type) (K, error) {
	var zero K
	if raw == nil {
		return zero, fmt.Errorf("nil key value")
	}
	value := reflect.ValueOf(raw)
	if value.Type().AssignableTo(target) {
		return value.Interface().(K), nil
	}
	if value.Type().ConvertibleTo(target) {
		return value.Convert(target).Interface().(K), nil
	}
	return zero, fmt.Errorf("cannot convert %T to %s", raw, target)
}
