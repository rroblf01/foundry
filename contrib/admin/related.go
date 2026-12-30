package admin

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v3/orm"
)

// relationLabels loads the String() of the objects referenced by the foreign
// key columns in display, like Django's changelist. Every relation is fetched
// with a single query for all visible rows. ListSelectRelated only affects
// which columns the list query selects.
func (admin *ModelAdmin) relationLabels(ctx context.Context, rows []map[string]any, display []string) (map[string]map[int64]string, error) {
	labels := make(map[string]map[int64]string)
	for _, name := range display {
		field, ok := admin.Field(name)
		if !ok || field.TargetTable == "" || labels[name] != nil || admin.isSensitive(name) {
			continue
		}
		ids := make([]int64, 0, len(rows))
		seen := make(map[int64]bool, len(rows))
		for _, row := range rows {
			id := toInt64(row[name])
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			continue
		}
		// Unregistered and composite-key targets keep showing the raw key.
		target := operationForTable(field.TargetTable)
		if target == nil || len(target.Schema.PrimaryKey) > 1 {
			continue
		}
		pk := primaryKeyName(target.Schema)
		items, err := target.NewQuery().Filter(pk+"__in", ids).All(ctx)
		if err != nil {
			return nil, err
		}
		values := make(map[int64]string, len(items))
		for _, item := range items {
			if id := relatedPK(item, pk); id != 0 {
				values[id] = relatedLabel(target, item)
			}
		}
		labels[name] = values
	}
	return labels, nil
}

// readonlyValue replaces a foreign key with the related object's label.
func (admin *ModelAdmin) readonlyValue(ctx context.Context, name string, value any) (any, error) {
	id := toInt64(value)
	if id <= 0 {
		return value, nil
	}
	labels, err := admin.relationLabels(ctx, []map[string]any{{name: value}}, []string{name})
	if err != nil {
		return nil, err
	}
	if label, ok := labels[name][id]; ok {
		return label, nil
	}
	return value, nil
}

func operationForTable(table string) *orm.Ops {
	for _, ops := range orm.Operations() {
		if ops.Schema.Table == table {
			return ops
		}
	}
	return nil
}

func relatedPK(item any, name string) int64 {
	value := reflect.ValueOf(item)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return 0
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return 0
	}
	field := value.FieldByName(name)
	if !field.IsValid() {
		return 0
	}
	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return field.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(field.Uint())
	}
	return 0
}

func relatedLabel(ops *orm.Ops, item any) string {
	if stringer, ok := item.(fmt.Stringer); ok {
		if text := stringer.String(); text != "" {
			return text
		}
	}
	value := reflect.ValueOf(item)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return fmt.Sprint(item)
	}
	names := append([]string(nil), ops.NaturalKey...)
	if len(names) == 0 {
		names = []string{"Name", "Title", "Username", "Slug", "Label", "Email"}
	}
	for _, name := range names {
		field := value.FieldByName(name)
		if field.IsValid() && field.Kind() == reflect.String && field.String() != "" {
			return field.String()
		}
	}
	for _, schemaField := range ops.Schema.Fields {
		if schemaField.PrimaryKey {
			continue
		}
		switch schemaField.Type {
		case "CharField", "TextField", "EmailField", "SlugField":
			field := value.FieldByName(schemaField.Name)
			if field.IsValid() && field.Kind() == reflect.String && field.String() != "" {
				return field.String()
			}
		}
	}
	if id := relatedPK(item, primaryKeyName(ops.Schema)); id != 0 {
		return fmt.Sprint(id)
	}
	return ""
}
