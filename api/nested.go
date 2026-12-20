package api

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

const maxNestedDepth = 8

func hasNestedRelations(input map[string]any, schema orm.SchemaModel) bool {
	for _, field := range schema.Fields {
		if field.Type != "ForeignKey" && field.Type != "OneToOne" {
			continue
		}
		raw, ok := lookupInput(input, field.Name, fieldJSONName(field.Name))
		if !ok {
			continue
		}
		if _, ok := raw.(map[string]any); ok {
			return true
		}
	}
	for _, relation := range schema.ManyToMany {
		raw, ok := lookupInput(input, relation.Name, fieldJSONName(relation.Name))
		if !ok {
			continue
		}
		if containsNestedMap(raw) {
			return true
		}
	}
	return false
}

func containsNestedMap(raw any) bool {
	switch typed := raw.(type) {
	case map[string]any:
		return true
	case []any:
		for _, item := range typed {
			if _, ok := item.(map[string]any); ok {
				return true
			}
		}
	}
	return false
}

// resolveNestedInput creates or updates nested ForeignKey/OneToOne objects
// and replaces their JSON objects with primary key values for the form.
func resolveNestedInput(ctx context.Context, input map[string]any, schema orm.SchemaModel, depth int) (map[string]any, error) {
	if depth > maxNestedDepth {
		return nil, errors.New("nested writes are too deep")
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = value
	}
	for _, field := range schema.Fields {
		if field.Type != "ForeignKey" && field.Type != "OneToOne" {
			continue
		}
		key, raw, ok := lookupNestedInput(output, field.Name, fieldJSONName(field.Name))
		if !ok {
			continue
		}
		nested, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		target := operationsByTable(field.TargetTable)
		if target == nil {
			return nil, &ValidationError{Errors: map[string][]string{
				fieldJSONName(field.Name): {"related model is not registered"},
			}}
		}
		pk, err := saveNestedMap(ctx, target, nested, depth+1)
		if err != nil {
			return nil, wrapNestedError(fieldJSONName(field.Name), err)
		}
		output[key] = pk
	}
	for _, relation := range schema.ManyToMany {
		key, raw, ok := lookupNestedInput(output, relation.Name, fieldJSONName(relation.Name))
		if !ok {
			continue
		}
		if !containsNestedMap(raw) {
			continue
		}
		target := operationsByTable(relation.TargetTable)
		if target == nil {
			return nil, &ValidationError{Errors: map[string][]string{
				fieldJSONName(relation.Name): {"related model is not registered"},
			}}
		}
		var items []any
		switch typed := raw.(type) {
		case map[string]any:
			items = []any{typed}
		case []any:
			items = typed
		}
		resolved := make([]any, 0, len(items))
		for _, item := range items {
			nested, ok := item.(map[string]any)
			if !ok {
				resolved = append(resolved, item)
				continue
			}
			pk, err := saveNestedMap(ctx, target, nested, depth+1)
			if err != nil {
				return nil, wrapNestedError(fieldJSONName(relation.Name), err)
			}
			resolved = append(resolved, pk)
		}
		output[key] = resolved
	}
	return output, nil
}

func wrapNestedError(field string, err error) error {
	var validation *ValidationError
	if errors.As(err, &validation) {
		messages := make([]string, 0)
		for _, list := range validation.Errors {
			messages = append(messages, list...)
		}
		if len(messages) == 0 {
			messages = []string{err.Error()}
		}
		return &ValidationError{Errors: map[string][]string{field: messages}}
	}
	return &ValidationError{Errors: map[string][]string{field: {err.Error()}}}
}

func operationsByTable(table string) *orm.Ops {
	for _, ops := range orm.Operations() {
		if ops.Table == table || ops.Schema.Table == table {
			return ops
		}
	}
	return nil
}

func primaryKeyField(schema orm.SchemaModel) (orm.SchemaField, error) {
	var found []orm.SchemaField
	for _, field := range schema.Fields {
		if field.PrimaryKey {
			found = append(found, field)
		}
	}
	if len(schema.PrimaryKey) > 0 {
		found = found[:0]
		for _, column := range schema.PrimaryKey {
			for _, field := range schema.Fields {
				if field.Column == column {
					found = append(found, field)
					break
				}
			}
		}
	}
	if len(found) != 1 {
		return orm.SchemaField{}, errors.New("nested writes require a single-column primary key")
	}
	return found[0], nil
}

func saveNestedMap(ctx context.Context, ops *orm.Ops, input map[string]any, depth int) (any, error) {
	pkField, err := primaryKeyField(ops.Schema)
	if err != nil {
		return nil, err
	}
	idKey, idRaw, hasID := lookupNestedInput(input, pkField.Name, fieldJSONName(pkField.Name), "id", "pk")
	if hasID {
		meaningful := 0
		for key := range input {
			if !isIDKey(key, pkField.Name) {
				meaningful++
			}
		}
		if meaningful == 0 {
			return idRaw, nil
		}
		existing, err := findNestedExisting(ctx, ops, pkField, idRaw)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, fmt.Errorf("related %s with id %v does not exist", ops.Name, idRaw)
		}
		_ = idKey
		saved, err := saveNestedModel(ctx, ops, input, existing, depth)
		if err != nil {
			return nil, err
		}
		return nestedPrimaryKey(saved, pkField), nil
	}
	saved, err := saveNestedModel(ctx, ops, input, nil, depth)
	if err != nil {
		return nil, err
	}
	return nestedPrimaryKey(saved, pkField), nil
}

func isIDKey(key, pkName string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(key, "_", ""))
	for _, candidate := range []string{pkName, fieldJSONName(pkName), "id", "pk"} {
		if normalized == strings.ToLower(strings.ReplaceAll(candidate, "_", "")) {
			return true
		}
	}
	return false
}

func findNestedExisting(ctx context.Context, ops *orm.Ops, pkField orm.SchemaField, id any) (any, error) {
	items, err := ops.NewQuery().Filter(pkField.Name, id).Limit(1).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items[0], nil
}

func saveNestedModel(ctx context.Context, ops *orm.Ops, input map[string]any, existing any, depth int) (any, error) {
	resolved, err := resolveNestedInput(ctx, input, ops.Schema, depth)
	if err != nil {
		return nil, err
	}
	model := existing
	if model == nil {
		model = ops.NewModel()
	}
	value := reflect.ValueOf(model)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return nil, errors.New("nested model is not a pointer")
	}
	value = value.Elem()
	for _, field := range ops.Schema.Fields {
		if field.PrimaryKey || field.Auto || field.AutoNow || field.AutoNowAdd || !field.Editable {
			continue
		}
		_, raw, ok := lookupNestedInput(resolved, field.Name, fieldJSONName(field.Name))
		if !ok {
			continue
		}
		target := value.FieldByName(field.Name)
		if !target.IsValid() || !target.CanSet() {
			continue
		}
		if field.Type == "ForeignKey" || field.Type == "OneToOne" {
			if err := assignNestedRelation(target, raw); err != nil {
				return nil, fmt.Errorf("%s: %w", fieldJSONName(field.Name), err)
			}
			continue
		}
		if field.Type == "FileField" || field.Type == "ImageField" {
			// Nested objects are JSON-only; upload files to the parent endpoint.
			continue
		}
		if err := db.AssignOne(target.Addr().Interface(), raw); err != nil {
			return nil, fmt.Errorf("%s: %w", fieldJSONName(field.Name), err)
		}
	}
	if err := orm.Validate(ctx, model); err != nil {
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			apiValidation := &ValidationError{Errors: map[string][]string{}}
			for field, messages := range validation.FieldMessages() {
				apiValidation.Errors[field] = append(apiValidation.Errors[field], messages...)
			}
			for _, message := range validation.Messages() {
				apiValidation.Errors["non_field_errors"] = append(apiValidation.Errors["non_field_errors"], message)
			}
			return nil, apiValidation
		}
		return nil, err
	}
	if existing == nil {
		if err := orm.CreateAny(ctx, model); err != nil {
			return nil, err
		}
	} else if err := orm.SaveAny(ctx, model); err != nil {
		return nil, err
	}
	return model, nil
}

func nestedPrimaryKey(model any, pkField orm.SchemaField) any {
	value := reflect.ValueOf(model)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if !value.IsValid() || value.Kind() != reflect.Struct {
		return nil
	}
	field := value.FieldByName(pkField.Name)
	if !field.IsValid() {
		return nil
	}
	return field.Interface()
}

func assignNestedRelation(target reflect.Value, raw any) error {
	if target.Kind() != reflect.Struct {
		return db.AssignOne(target.Addr().Interface(), raw)
	}
	idField := target.FieldByName("ID")
	keyField := target.FieldByName("Key")
	valueField := target.FieldByName("Value")
	if valueField.IsValid() && valueField.CanSet() {
		valueField.SetZero()
	}
	if raw == nil || raw == "" {
		if idField.IsValid() && idField.CanSet() {
			idField.SetInt(0)
		}
		if keyField.IsValid() && keyField.CanSet() {
			keyField.Set(reflect.Zero(keyField.Type()))
		}
		return nil
	}
	if numeric, ok := nestedInt64(raw); ok {
		if idField.IsValid() && idField.CanSet() {
			idField.SetInt(numeric)
			if keyField.IsValid() && keyField.CanSet() {
				keyField.Set(reflect.Zero(keyField.Type()))
			}
			return nil
		}
	}
	if keyField.IsValid() && keyField.CanSet() {
		if value, ok := raw.(string); ok {
			if numeric, err := strconv.ParseInt(value, 10, 64); err == nil && idField.IsValid() && idField.CanSet() {
				idField.SetInt(numeric)
				keyField.Set(reflect.Zero(keyField.Type()))
				return nil
			}
		}
		keyField.Set(reflect.ValueOf(raw))
		if idField.IsValid() && idField.CanSet() {
			idField.SetInt(0)
		}
		return nil
	}
	return fmt.Errorf("unsupported relation value %T", raw)
}

func nestedInt64(raw any) (int64, bool) {
	switch typed := raw.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed), true
		}
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		if err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func lookupNestedInput(input map[string]any, names ...string) (string, any, bool) {
	for _, name := range names {
		if value, ok := input[name]; ok {
			return name, value, true
		}
	}
	for key, value := range input {
		for _, name := range names {
			if strings.EqualFold(key, name) {
				return key, value, true
			}
		}
	}
	return "", nil, false
}
