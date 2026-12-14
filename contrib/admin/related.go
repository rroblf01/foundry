package admin

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v2/orm"
)

// relationLabels loads the labels for list_select_related columns. Every
// relation is fetched with a single query for all visible rows.
func (admin *ModelAdmin) relationLabels(ctx context.Context, rows []map[string]any, display []string) (map[string]map[int64]string, error) {
	if len(admin.Options.ListSelectRelated) == 0 {
		return nil, nil
	}
	displayed := make(map[string]bool, len(display))
	for _, name := range display {
		displayed[name] = true
	}
	byName := make(map[string]orm.SchemaField, len(admin.Schema.Fields))
	for _, field := range admin.Schema.Fields {
		byName[field.Name] = field
	}
	labels := make(map[string]map[int64]string)
	for _, name := range admin.Options.ListSelectRelated {
		if !displayed[name] {
			continue
		}
		field := byName[name]
		target := operationForTable(field.TargetTable)
		if target == nil {
			return nil, fmt.Errorf("admin: no model registered for table %q", field.TargetTable)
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
		items, err := target.NewQuery().Filter(primaryKeyName(target.Schema)+"__in", ids).All(ctx)
		if err != nil {
			return nil, err
		}
		values := make(map[int64]string, len(items))
		for _, item := range items {
			id := relatedPK(item, primaryKeyName(target.Schema))
			if id == 0 {
				continue
			}
			values[id] = relatedLabel(target, item)
		}
		labels[name] = values
	}
	return labels, nil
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
