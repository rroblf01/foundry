package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v2/db"
	"github.com/rroblf01/foundry/v2/errs"
)

// GetOrCreate returns the object matching the lookup pairs, creating it from
// the defaults when it does not exist. The boolean reports whether the object
// was created.
func (qs *QuerySet[T]) GetOrCreate(ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	item, err := qs.Get(ctx, pairs...)
	if err == nil {
		return item, false, nil
	}
	if !errors.Is(err, errs.ErrDoesNotExist) {
		return nil, false, err
	}
	model := new(T)
	value := reflect.ValueOf(model).Elem()
	if err := qs.meta.applyValues(value, defaults); err != nil {
		return nil, false, err
	}
	lookupValues, err := pairsToValues(pairs)
	if err != nil {
		return nil, false, err
	}
	if err := qs.meta.applyValues(value, lookupValues); err != nil {
		return nil, false, err
	}
	if err := qs.Create(ctx, model); err != nil {
		// A concurrent request may have created the row between Get and
		// Create; retry the read when the conflict is a unique violation.
		if errors.Is(err, errs.ErrIntegrity) {
			if existing, getErr := qs.Get(ctx, pairs...); getErr == nil {
				return existing, false, nil
			}
		}
		return nil, false, err
	}
	return model, true, nil
}

// UpdateOrCreate returns the matching object after applying defaults, creating
// it when needed.
func (qs *QuerySet[T]) UpdateOrCreate(ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	item, err := qs.Get(ctx, pairs...)
	if err == nil {
		value := reflect.ValueOf(item).Elem()
		if err := qs.meta.applyValues(value, defaults); err != nil {
			return nil, false, err
		}
		if err := Save(ctx, item); err != nil {
			return nil, false, err
		}
		return item, false, nil
	}
	if !errors.Is(err, errs.ErrDoesNotExist) {
		return nil, false, err
	}
	model := new(T)
	value := reflect.ValueOf(model).Elem()
	if err := qs.meta.applyValues(value, defaults); err != nil {
		return nil, false, err
	}
	lookupValues, err := pairsToValues(pairs)
	if err != nil {
		return nil, false, err
	}
	if err := qs.meta.applyValues(value, lookupValues); err != nil {
		return nil, false, err
	}
	if err := qs.Create(ctx, model); err != nil {
		if errors.Is(err, errs.ErrIntegrity) {
			if existing, getErr := qs.Get(ctx, pairs...); getErr == nil {
				return existing, false, nil
			}
		}
		return nil, false, err
	}
	return model, true, nil
}

// InBulk returns the rows with the given primary keys, indexed by id.
//
// Deprecated: use InBulkBy or InBulkKeys. InBulk will be removed in 2.0.
func (qs *QuerySet[T]) InBulk(ctx context.Context, ids []int64) (map[int64]*T, error) {
	out := make(map[int64]*T, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	filter := "ID__in"
	if len(qs.meta.PK) == 1 {
		filter = qs.meta.PK[0].GoName + "__in"
	}
	items, err := qs.Filter(filter, ids).All(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		out[qs.meta.pkValueInt64(reflect.ValueOf(&items[i]).Elem())] = &items[i]
	}
	return out, nil
}

// Latest returns the object with the greatest value of field.
func (qs *QuerySet[T]) Latest(ctx context.Context, fields ...string) (*T, error) {
	field, err := qs.latestField(fields)
	if err != nil {
		return nil, err
	}
	items, err := qs.OrderBy("-" + field).Limit(1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: %s has no rows", errs.ErrDoesNotExist, qs.meta.GoType.Name())
	}
	return &items[0], nil
}

// Earliest returns the object with the smallest value of field.
func (qs *QuerySet[T]) Earliest(ctx context.Context, fields ...string) (*T, error) {
	field, err := qs.latestField(fields)
	if err != nil {
		return nil, err
	}
	items, err := qs.OrderBy(field).Limit(1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: %s has no rows", errs.ErrDoesNotExist, qs.meta.GoType.Name())
	}
	return &items[0], nil
}

func (qs *QuerySet[T]) latestField(fields []string) (string, error) {
	if len(fields) > 0 && fields[0] != "" {
		return fields[0], nil
	}
	if qs.meta.GetLatestBy != "" {
		return qs.meta.GetLatestBy, nil
	}
	return "", errs.ImproperlyConfigured(
		"foundry: %s has no Meta.GetLatestBy; pass a field", qs.meta.GoType.Name())
}

// BulkUpdate updates the given fields of every model. All models must be
// saved and have a primary key.
func (qs *QuerySet[T]) BulkUpdate(ctx context.Context, models []T, fields ...string) error {
	if len(models) == 0 {
		return nil
	}
	names := append([]string(nil), fields...)
	if len(names) == 0 {
		for _, field := range qs.meta.Fields {
			if !field.PrimaryKey {
				names = append(names, field.GoName)
			}
		}
	}
	for _, name := range names {
		field := qs.meta.FieldFor(name)
		if field == nil {
			return errs.ImproperlyConfigured("foundry: %s has no field %q", qs.meta.GoType.Name(), name)
		}
		if field.PrimaryKey {
			return errs.ImproperlyConfigured("foundry: cannot bulk update the primary key")
		}
	}
	return Atomic(ctx, func(ctx context.Context) error {
		for i := range models {
			value := reflect.ValueOf(&models[i]).Elem()
			keys := qs.meta.pkValues(value)
			if pkIsZeroTuple(keys) {
				return fmt.Errorf("%w: %s has no primary key", errs.ErrDoesNotExist, qs.meta.GoType.Name())
			}
			if err := qs.meta.checkUnique(ctx, value, keys); err != nil {
				return err
			}
			pairs := make([]any, 0, len(names)*2)
			for _, name := range names {
				field := qs.meta.FieldFor(name)
				raw, err := qs.meta.fieldValue(value, field)
				if err != nil {
					return err
				}
				pairs = append(pairs, name, raw)
			}
			base := Objects[T]()
			base.alias = qs.alias
			for i, field := range qs.meta.PK {
				base = base.Filter(field.GoName, keys[i])
			}
			if _, err := base.Update(ctx, pairs...); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetOrCreate is the package-level form of QuerySet.GetOrCreate.
func GetOrCreate[T any](ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	return Objects[T]().GetOrCreate(ctx, defaults, pairs...)
}

// UpdateOrCreate is the package-level form of QuerySet.UpdateOrCreate.
func UpdateOrCreate[T any](ctx context.Context, defaults map[string]any, pairs ...any) (*T, bool, error) {
	return Objects[T]().UpdateOrCreate(ctx, defaults, pairs...)
}

// InBulk loads models by int64 primary key. It is kept for compatibility with
// the original API; new code should use InBulkBy for arbitrary comparable keys
// or InBulkKeys for composite keys.
//
// Deprecated: use InBulkBy or InBulkKeys. InBulk will be removed in 2.0.
func InBulk[T any](ctx context.Context, ids []int64) (map[int64]*T, error) {
	return Objects[T]().InBulk(ctx, ids)
}

// BulkUpdate is the package-level form of QuerySet.BulkUpdate.
func BulkUpdate[T any](ctx context.Context, models []T, fields ...string) error {
	return Objects[T]().BulkUpdate(ctx, models, fields...)
}

func (m *ModelMeta) applyValues(value reflect.Value, values map[string]any) error {
	for name, raw := range values {
		if strings.Contains(name, "__") {
			return errs.ImproperlyConfigured(
				"foundry: cannot assign lookup %q when creating a model", name)
		}
		field := m.FieldFor(name)
		if field == nil {
			return errs.ImproperlyConfigured("foundry: %s has no field %q", m.GoType.Name(), name)
		}
		target := value.FieldByIndex(field.Index)
		if !target.CanAddr() || !target.CanSet() {
			return errs.ImproperlyConfigured("foundry: field %s is not settable", field.GoName)
		}
		if err := db.AssignOne(target.Addr().Interface(), raw); err != nil {
			return fmt.Errorf("foundry: assign %s.%s: %w", m.GoType.Name(), field.GoName, err)
		}
	}
	return nil
}

func pairsToValues(pairs []any) (map[string]any, error) {
	if len(pairs)%2 != 0 {
		return nil, errs.ImproperlyConfigured("foundry: lookup arguments must be field/value pairs")
	}
	values := make(map[string]any, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		name, ok := pairs[i].(string)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: lookup field must be a string")
		}
		values[name] = pairs[i+1]
	}
	return values, nil
}
