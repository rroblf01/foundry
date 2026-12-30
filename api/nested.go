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

// NestedWrite opts one relation into nested object writes.
type NestedWrite struct {
	// Create allows an object without a primary key to insert a related row.
	Create bool
	// Update allows an object with a primary key and other values to modify
	// that row. Any primary key is accepted unless Authorize rejects it.
	Update bool
	// Fields lists the related-model fields a nested object may set, as Go or
	// JSON names. Any other key is rejected.
	Fields []string
	// Authorize runs before a related row is written, with the stored row on
	// update and nil on create. Returning an error rejects the request.
	Authorize func(ctx context.Context, existing any) error
	// Nested opts relations of the related model into nested writes. The
	// relation name must also appear in Fields.
	Nested map[string]NestedWrite
}

// AllowNested lets requests create or update the rows behind relation, a
// ForeignKey, OneToOne or many-to-many field of the serializer. Call it while
// setting the serializer up: it is not safe for use during requests.
//
// Nested writes do not run the permissions or querysets of the related model's
// own ViewSet; use write.Authorize to restrict which rows may change.
func (s *Serializer[T]) AllowNested(relation string, write NestedWrite) error {
	field, ok := s.byName[normalize(relation)]
	if !ok || !isRelationType(field.Type) || !s.exposes(field.Name) || !writableField(field) {
		return fmt.Errorf("api: %q is not a writable relation of the %s serializer", relation, s.schema.Name)
	}
	checked, err := checkNestedWrite(field.TargetTable, write)
	if err != nil {
		return fmt.Errorf("api: nested %q: %w", relation, err)
	}
	if s.nested == nil {
		s.nested = make(map[string]NestedWrite)
	}
	s.nested[field.Name] = checked
	return nil
}

func isRelationType(kind string) bool {
	return kind == "ForeignKey" || kind == "OneToOne" || kind == "ManyToMany"
}

func (s *Serializer[T]) exposes(goName string) bool {
	for _, field := range s.fields {
		if field.Name == goName {
			return true
		}
	}
	return false
}

// checkNestedWrite validates write against the related model and keys its
// Fields and Nested entries by Go name.
func checkNestedWrite(table string, write NestedWrite) (NestedWrite, error) {
	target := operationsByTable(table)
	if target == nil {
		return write, errors.New("related model is not registered")
	}
	find := func(name string) (orm.SchemaField, bool) {
		for _, field := range target.Schema.Fields {
			if normalize(name) == normalize(field.Name) || normalize(name) == normalize(fieldJSONName(field.Name)) {
				return field, true
			}
		}
		return orm.SchemaField{}, false
	}
	names := make([]string, 0, len(write.Fields))
	allowed := make(map[string]bool, len(write.Fields))
	for _, name := range write.Fields {
		field, ok := find(name)
		if !ok || !writableField(field) || field.Type == "FileField" || field.Type == "ImageField" {
			return write, fmt.Errorf("field %q cannot be written through a nested object", name)
		}
		names = append(names, field.Name)
		allowed[field.Name] = true
	}
	children := make(map[string]NestedWrite, len(write.Nested))
	for name, child := range write.Nested {
		field, ok := find(name)
		if !ok || !allowed[field.Name] || (field.Type != "ForeignKey" && field.Type != "OneToOne") {
			return write, fmt.Errorf("nested relation %q must be a ForeignKey or OneToOne listed in Fields", name)
		}
		checked, err := checkNestedWrite(field.TargetTable, child)
		if err != nil {
			return write, fmt.Errorf("nested %q: %w", name, err)
		}
		children[field.Name] = checked
	}
	write.Fields = names
	write.Nested = children
	return write, nil
}

// nestedRule says whether a relation accepts objects. A nil write accepts only
// references by primary key.
type nestedRule struct{ write *NestedWrite }

func (s *Serializer[T]) nestedRules() map[string]nestedRule {
	rules := make(map[string]nestedRule)
	for _, field := range s.fields {
		if !isRelationType(field.Type) || !writableField(field) {
			continue
		}
		rule := nestedRule{}
		if write, ok := s.nested[field.Name]; ok {
			rule.write = &write
		}
		rules[field.Name] = rule
	}
	return rules
}

func nestedError(field, message string) error {
	return &ValidationError{Errors: map[string][]string{field: {message}}}
}

// resolveNestedInput writes the nested objects allowed by rules and replaces
// them with primary key values for the form.
func resolveNestedInput(ctx context.Context, input map[string]any, schema orm.SchemaModel, rules map[string]nestedRule, depth int) (map[string]any, error) {
	if depth > maxNestedDepth {
		return nil, errors.New("nested writes are too deep")
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = value
	}
	resolve := func(name, table string, nested map[string]any) (any, error) {
		rule, ok := rules[name]
		if !ok {
			return nil, nestedError(fieldJSONName(name), "This relation cannot be written.")
		}
		target := operationsByTable(table)
		if target == nil {
			return nil, nestedError(fieldJSONName(name), "related model is not registered")
		}
		pk, err := saveNestedMap(ctx, target, nested, rule.write, depth+1)
		if err != nil {
			return nil, wrapNestedError(fieldJSONName(name), err)
		}
		return pk, nil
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
		pk, err := resolve(field.Name, field.TargetTable, nested)
		if err != nil {
			return nil, err
		}
		output[key] = pk
	}
	for _, relation := range schema.ManyToMany {
		key, raw, ok := lookupNestedInput(output, relation.Name, fieldJSONName(relation.Name))
		if !ok || !containsNestedMap(raw) {
			continue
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
			pk, err := resolve(relation.Name, relation.TargetTable, nested)
			if err != nil {
				return nil, err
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

func saveNestedMap(ctx context.Context, ops *orm.Ops, input map[string]any, write *NestedWrite, depth int) (any, error) {
	pkField, err := primaryKeyField(ops.Schema)
	if err != nil {
		return nil, err
	}
	_, idRaw, hasID := lookupNestedInput(input, pkField.Name, fieldJSONName(pkField.Name), "id", "pk")
	meaningful := 0
	for key := range input {
		if !isIDKey(key, pkField.Name) {
			meaningful++
		}
	}
	if hasID && meaningful == 0 {
		switch idRaw.(type) {
		case map[string]any, []any:
			return nil, errors.New("invalid primary key")
		}
		return idRaw, nil
	}
	switch {
	case write == nil:
		return nil, errors.New("nested writes are not allowed for this relation")
	case hasID && !write.Update:
		return nil, errors.New("updating related objects is not allowed")
	case !hasID && !write.Create:
		return nil, errors.New("creating related objects is not allowed")
	}
	allowed := make(map[string]bool, len(write.Fields)*2)
	for _, name := range write.Fields {
		allowed[normalize(name)] = true
		allowed[normalize(fieldJSONName(name))] = true
	}
	for key := range input {
		if !isIDKey(key, pkField.Name) && !allowed[normalize(key)] {
			return nil, fmt.Errorf("field %q cannot be set through a nested object", key)
		}
	}
	var existing any
	if hasID {
		existing, err = findNestedExisting(ctx, ops, pkField, idRaw)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, fmt.Errorf("related %s with id %v does not exist", ops.Name, idRaw)
		}
	}
	if write.Authorize != nil {
		if err := write.Authorize(ctx, existing); err != nil {
			return nil, err
		}
	}
	saved, err := saveNestedModel(ctx, ops, input, existing, write, depth)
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

func saveNestedModel(ctx context.Context, ops *orm.Ops, input map[string]any, existing any, write *NestedWrite, depth int) (any, error) {
	rules := make(map[string]nestedRule, len(write.Fields))
	writable := make(map[string]bool, len(write.Fields))
	for _, name := range write.Fields {
		writable[name] = true
		rule := nestedRule{}
		if child, ok := write.Nested[name]; ok {
			rule.write = &child
		}
		rules[name] = rule
	}
	resolved, err := resolveNestedInput(ctx, input, ops.Schema, rules, depth)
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
		if !writableField(field) || !writable[field.Name] {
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
		if isDocumentType(field.Type) {
			decoded, err := decodeDocument(target.Type(), raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", fieldJSONName(field.Name), err)
			}
			target.Set(decoded)
			continue
		}
		if err := db.AssignOne(target.Addr().Interface(), raw); err != nil {
			return nil, fmt.Errorf("%s: %w", fieldJSONName(field.Name), err)
		}
	}
	if err := orm.Validate(ctx, model); err != nil {
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			return nil, fromModelValidation(validation)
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
