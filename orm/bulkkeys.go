package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"
)

// InBulkKeys fetches rows by composite or single primary keys. Each key must
// contain one value per primary-key field in Meta.PrimaryKey order.
func (qs *QuerySet[T]) InBulkKeys(ctx context.Context, keys [][]any) (map[string]*T, error) {
	out := make(map[string]*T, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	if len(qs.meta.PK) == 0 {
		return nil, fmt.Errorf("foundry: %s has no primary key", qs.meta.GoType.Name())
	}
	var condition *QExpr
	for _, key := range keys {
		if len(key) != len(qs.meta.PK) {
			return nil, fmt.Errorf("foundry: %s expects %d key values, got %d",
				qs.meta.GoType.Name(), len(qs.meta.PK), len(key))
		}
		pairs := make([]any, 0, len(key)*2)
		for i, field := range qs.meta.PK {
			pairs = append(pairs, field.GoName, key[i])
		}
		part := Q(pairs...)
		if condition == nil {
			condition = part
		} else {
			condition = condition.Or(part)
		}
	}
	items, err := qs.FilterQ(condition).All(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		values := qs.meta.pkValues(reflect.ValueOf(&items[i]).Elem())
		out[keyString(values)] = &items[i]
	}
	return out, nil
}

// InBulkKeys is the package-level form of QuerySet.InBulkKeys.
func InBulkKeys[T any](ctx context.Context, keys [][]any) (map[string]*T, error) {
	return Objects[T]().InBulkKeys(ctx, keys)
}

func keyString(values []any) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprint(normalizeKey(value))
	}
	return strings.Join(parts, "\x1f")
}
