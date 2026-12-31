package orm

import (
	"context"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/templatehook"
)

func init() { templatehook.Reverse = templateReverse }

// templateReverse follows a reverse relation from a template under the name
// Django gives it: the related_name or, without one, "<model>_set", and the
// bare model name for a one-to-one relation.
func templateReverse(ctx context.Context, object any, name string) (any, bool, error) {
	value := reflect.ValueOf(object)
	for value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil, false, nil
	}
	meta, ok := lookupMeta(value.Type())
	if !ok || len(meta.PK) != 1 {
		return nil, false, nil
	}
	lookup, set := strings.CutSuffix(name, "_set")
	child, field, err := meta.reverseRelation(lookup)
	if err != nil || field == nil {
		return nil, false, err
	}
	one := field.Relation == OneToOne
	if defaultName := field.RelatedName == ""; set != (defaultName && !one) {
		return nil, false, nil
	}
	opsMu.RLock()
	ops := opsByType[child.GoType]
	opsMu.RUnlock()
	if ops == nil {
		return nil, false, nil
	}
	key := fieldAt(value, meta.PK[0].Index)
	filter := field.GoName
	if field.Relation == ManyToMany {
		filter += "__pk"
	}
	load := func(ctx context.Context) ([]any, error) {
		// An unsaved object has no related rows.
		if key.IsZero() {
			return []any{}, nil
		}
		return ops.NewQuery().Filter(filter, key.Interface()).All(ctx)
	}
	if !one {
		return templatehook.Many{Load: func(ctx context.Context) (any, error) { return load(ctx) }}, true, nil
	}
	rows, err := load(ctx)
	if err != nil || len(rows) == 0 {
		return nil, true, err
	}
	return rows[0], true, nil
}
