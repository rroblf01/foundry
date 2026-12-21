package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// Execute parses and runs a GraphQL document against the schema.
func (s *Schema) Execute(ctx context.Context, document string, variables map[string]any, operationName string) (result *Result) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = &Result{Errors: []FieldError{{Message: fmt.Sprintf("graphql: resolver panic: %v", recovered)}}}
		}
	}()
	if s == nil {
		return &Result{Errors: []FieldError{{Message: "graphql: nil schema"}}}
	}
	operations, fragments, err := parseDocument(document)
	if err != nil {
		return &Result{Errors: []FieldError{{Message: err.Error()}}}
	}
	var op *operation
	if operationName != "" {
		for _, candidate := range operations {
			if candidate.name == operationName {
				op = candidate
				break
			}
		}
		if op == nil {
			return &Result{Errors: []FieldError{{Message: fmt.Sprintf("Unknown operation named %q.", operationName)}}}
		}
	} else {
		if len(operations) == 0 {
			return &Result{Errors: []FieldError{{Message: "No operation provided."}}}
		}
		if len(operations) > 1 {
			return &Result{Errors: []FieldError{{Message: "Must provide operation name if query contains multiple operations."}}}
		}
		op = operations[0]
	}
	coerced, err := coerceVariables(op.variables, variables)
	if err != nil {
		return &Result{Errors: []FieldError{{Message: err.Error()}}}
	}
	root := s.Query
	if op.kind == "mutation" {
		root = s.Mutation
	}
	if root == nil {
		return &Result{Errors: []FieldError{{Message: "Schema does not define a " + op.kind + " root type."}}}
	}
	executor := &executionContext{
		schema:    s,
		fragments: fragments,
		variables: coerced,
		operation: op.name,
		ctx:       ctx,
	}
	data, _ := executor.executeSelectionSet(root, nil, op.selection, nil, 0)
	result = &Result{Data: data}
	if len(executor.errors) > 0 {
		result.Errors = executor.errors
	}
	return result
}

type executionContext struct {
	schema    *Schema
	fragments map[string]*fragment
	variables map[string]any
	operation string
	ctx       context.Context
	errors    []FieldError
	fields    int
}

const (
	maxGraphQLNesting = 64
	maxGraphQLFields  = 100000
)

func (e *executionContext) addError(path []any, message string) {
	e.errors = append(e.errors, FieldError{Message: message, Path: append([]any(nil), path...)})
}

func (e *executionContext) executeSelectionSet(object *ObjectType, source any, selections []selection, path []any, depth int) (map[string]any, bool) {
	if depth > maxGraphQLNesting {
		e.addError(path, "Query nesting is too deep.")
		return nil, false
	}
	out := make(map[string]any)
	for _, item := range selections {
		if item.fragment != "" {
			fragment, ok := e.fragments[item.fragment]
			if !ok {
				e.addError(path, fmt.Sprintf("Unknown fragment %q.", item.fragment))
				continue
			}
			if !e.typeMatches(object, fragment.TypeCondition) {
				continue
			}
			values, _ := e.executeSelectionSet(object, source, fragment.Selection, path, depth+1)
			for key, value := range values {
				out[key] = value
			}
			continue
		}
		if item.inline != nil {
			if !e.directivesAllow(item.inline.directives) {
				continue
			}
			if !e.typeMatches(object, item.inline.typeCondition) {
				continue
			}
			values, _ := e.executeSelectionSet(object, source, item.inline.selection, path, depth+1)
			for key, value := range values {
				out[key] = value
			}
			continue
		}
		fieldSel := item.field
		if fieldSel == nil {
			continue
		}
		if !e.directivesAllow(fieldSel.directives) {
			continue
		}
		key := fieldSel.name
		if fieldSel.alias != "" {
			key = fieldSel.alias
		}
		fieldPath := append(append([]any(nil), path...), key)
		e.fields++
		if e.fields > maxGraphQLFields {
			e.addError(fieldPath, "Query is too complex.")
			continue
		}
		if fieldSel.name == "__typename" {
			out[key] = object.Name
			continue
		}
		field, ok := object.Lookup(fieldSel.name)
		if !ok {
			e.addError(fieldPath, fmt.Sprintf("Cannot query field %q on type %q.", fieldSel.name, object.Name))
			continue
		}
		args, err := e.resolveArguments(field, fieldSel.args)
		if err != nil {
			e.addError(fieldPath, err.Error())
			out[key] = nil
			continue
		}
		info := ResolveInfo{
			FieldName:  field.Name,
			Path:       fieldPath,
			Variables:  e.variables,
			Operation:  e.operation,
			ParentType: object.Name,
		}
		var value any
		if field.Resolve != nil {
			value, err = field.Resolve(e.ctx, source, args, info)
			if err != nil {
				e.addError(fieldPath, err.Error())
				out[key] = nil
				continue
			}
		} else {
			value = resolveDefault(source, field.Name)
		}
		completed, nonNullFailed := e.completeValue(field.Type, value, fieldSel.selection, fieldPath, depth)
		if nonNullFailed {
			return nil, true
		}
		out[key] = completed
	}
	return out, false
}

func (e *executionContext) typeMatches(object *ObjectType, condition string) bool {
	if condition == "" || condition == object.Name {
		return true
	}
	return false
}

func (e *executionContext) directivesAllow(directives []directive) bool {
	for _, dir := range directives {
		switch dir.name {
		case "skip":
			val, _ := e.evalValue(dir.args["if"])
			if truthyValue(val) {
				return false
			}
		case "include":
			val, _ := e.evalValue(dir.args["if"])
			if !truthyValue(val) {
				return false
			}
		}
	}
	return true
}

func (e *executionContext) resolveArguments(field Field, provided map[string]value) (map[string]any, error) {
	out := make(map[string]any, len(field.Args))
	defs := make(map[string]Argument, len(field.Args))
	for _, arg := range field.Args {
		defs[arg.Name] = arg
	}
	for name := range provided {
		if _, ok := defs[name]; !ok {
			return nil, fmt.Errorf("Unknown argument %q on field %q.", name, field.Name)
		}
	}
	for _, arg := range field.Args {
		raw, ok := provided[arg.Name]
		if !ok {
			if arg.DefaultValue != nil {
				out[arg.Name] = arg.DefaultValue
				continue
			}
			if isNonNull(arg.Type) {
				return nil, fmt.Errorf("Field %q argument %q of type %s is required but not provided.", field.Name, arg.Name, arg.Type.String())
			}
			out[arg.Name] = nil
			continue
		}
		val, err := e.evalValue(raw)
		if err != nil {
			return nil, err
		}
		coerced, err := coerceInputValue(arg.Type, val, arg.Name)
		if err != nil {
			return nil, err
		}
		out[arg.Name] = coerced
	}
	return out, nil
}

func (e *executionContext) evalValue(v value) (any, error) {
	switch v.kind {
	case valueNull:
		return nil, nil
	case valueVariable:
		val, ok := e.variables[v.text]
		if !ok {
			return nil, fmt.Errorf("Variable %q is not defined.", v.text)
		}
		return val, nil
	case valueString, valueEnum:
		return v.text, nil
	case valueInt:
		parsed, err := strconv.ParseInt(v.text, 10, 64)
		if err != nil {
			return nil, err
		}
		return parsed, nil
	case valueFloat:
		parsed, err := strconv.ParseFloat(v.text, 64)
		if err != nil {
			return nil, err
		}
		return parsed, nil
	case valueBool:
		return v.text == "true", nil
	case valueList:
		out := make([]any, len(v.list))
		for i, item := range v.list {
			val, err := e.evalValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = val
		}
		return out, nil
	case valueObject:
		out := make(map[string]any, len(v.object))
		for key, item := range v.object {
			val, err := e.evalValue(item)
			if err != nil {
				return nil, err
			}
			out[key] = val
		}
		return out, nil
	}
	return nil, nil
}

func evalValue(v value, variables map[string]any) (any, error) {
	exec := &executionContext{variables: variables}
	return exec.evalValue(v)
}

func coerceVariables(defs []variableDef, supplied map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(defs))
	for _, def := range defs {
		val, ok := supplied[def.Name]
		if !ok || val == nil {
			if def.HasDefault {
				out[def.Name] = def.DefaultValue
				continue
			}
			if isNonNull(def.Type) {
				return nil, fmt.Errorf("Variable \"$%s\" of required type \"%s\" was not provided.", def.Name, def.Type.String())
			}
			out[def.Name] = nil
			continue
		}
		coerced, err := coerceInputValue(def.Type, val, "$"+def.Name)
		if err != nil {
			return nil, err
		}
		out[def.Name] = coerced
	}
	for name, val := range supplied {
		if _, defined := out[name]; defined {
			continue
		}
		// Unknown variables are accepted like GraphQL implementations that
		// ignore extras, but keep the value available to resolvers.
		out[name] = val
	}
	return out, nil
}

func coerceInputValue(typ Type, value any, label string) (any, error) {
	if value == nil {
		if isNonNull(typ) {
			return nil, fmt.Errorf("Expected non-null value for %s of type %s.", label, typ.String())
		}
		return nil, nil
	}
	typ = unwrapNonNull(typ)
	switch t := typ.(type) {
	case *listType:
		rv := reflect.ValueOf(value)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			out := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				item, err := coerceInputValue(t.of, rv.Index(i).Interface(), label)
				if err != nil {
					return nil, err
				}
				out[i] = item
			}
			return out, nil
		}
		item, err := coerceInputValue(t.of, value, label)
		if err != nil {
			return nil, err
		}
		return []any{item}, nil
	case *namedType:
		switch t.name {
		case "Int":
			switch n := value.(type) {
			case int:
				return int64(n), nil
			case int32:
				return int64(n), nil
			case int64:
				return n, nil
			case float64:
				if n != float64(int64(n)) {
					return nil, fmt.Errorf("Variable %s got non-integer value %v.", label, n)
				}
				return int64(n), nil
			case json.Number:
				parsed, err := n.Int64()
				if err != nil {
					return nil, fmt.Errorf("Variable %s got invalid integer %q.", label, n)
				}
				return parsed, nil
			case string:
				parsed, err := strconv.ParseInt(n, 10, 64)
				if err != nil {
					return nil, fmt.Errorf("Variable %s got invalid integer %q.", label, n)
				}
				return parsed, nil
			}
		case "Float":
			switch n := value.(type) {
			case float64:
				return n, nil
			case float32:
				return float64(n), nil
			case int:
				return float64(n), nil
			case int64:
				return float64(n), nil
			case json.Number:
				parsed, err := n.Float64()
				if err != nil {
					return nil, fmt.Errorf("Variable %s got invalid float %q.", label, n)
				}
				return parsed, nil
			}
		case "Boolean":
			if _, ok := value.(bool); ok {
				return value, nil
			}
		case "ID":
			if s, ok := value.(string); ok {
				return s, nil
			}
			if id, ok := numericIDValue(value); ok {
				return id, nil
			}
		case "String":
			if s, ok := value.(string); ok {
				return s, nil
			}
			if isIntLike(value) {
				return fmt.Sprint(value), nil
			}
		default:
			if object, ok := value.(map[string]any); ok {
				return object, nil
			}
			if named, ok := value.(map[string]interface{}); ok {
				return named, nil
			}
			return value, nil
		}
		return nil, fmt.Errorf("Variable %s got invalid value %v for type %s.", label, value, typ.String())
	}
	return value, nil
}

func numericIDValue(value any) (any, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed), true
		}
	case float32:
		if typed == float32(int64(typed)) {
			return int64(typed), true
		}
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed, true
		}
	}
	return nil, false
}

func isIntLike(value any) bool {
	switch value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	}
	return false
}

func (e *executionContext) completeValue(typ Type, value any, selections []selection, path []any, depth int) (any, bool) {
	if value == nil {
		if isNonNull(typ) {
			e.addError(path, fmt.Sprintf("Cannot return null for non-nullable field at %s.", pathString(path)))
			return nil, true
		}
		return nil, false
	}
	typ = unwrapNonNull(typ)
	if list, ok := typ.(*listType); ok {
		rv := reflect.ValueOf(value)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				return nil, false
			}
			rv = rv.Elem()
		}
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			e.addError(path, "Expected list value.")
			return nil, false
		}
		out := make([]any, 0, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			itemPath := append(append([]any(nil), path...), i)
			item, failed := e.completeValue(list.of, rv.Index(i).Interface(), selections, itemPath, depth)
			if failed {
				if isNonNull(list.of) {
					return nil, true
				}
				out = append(out, nil)
				continue
			}
			out = append(out, item)
		}
		return out, false
	}
	typeName := ""
	var directObject *ObjectType
	switch typed := typ.(type) {
	case *namedType:
		typeName = typed.name
	case *ObjectType:
		directObject = typed
		typeName = typed.Name
	default:
		return value, false
	}
	object := directObject
	if object == nil {
		object = e.schema.Types[typeName]
	}
	if object != nil {
		rv := reflect.ValueOf(value)
		for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
			if rv.IsNil() {
				if isNonNull(typ) {
					return nil, true
				}
				return nil, false
			}
			rv = rv.Elem()
		}
		if rv.Kind() == reflect.Map || rv.Kind() == reflect.Struct {
			completed, failed := e.executeSelectionSet(object, value, selections, path, depth+1)
			if failed {
				return nil, true
			}
			return completed, false
		}
		e.addError(path, fmt.Sprintf("Expected object value for type %s.", object.Name))
		return nil, false
	}
	switch typeName {
	case "String":
		return scalarString(value), false
	case "ID":
		return scalarString(value), false
	case "Int":
		return scalarInt(value), false
	case "Float":
		return scalarFloat(value), false
	case "Boolean":
		if b, ok := value.(bool); ok {
			return b, false
		}
		return truthyValue(value), false
	default:
		return value, false
	}
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	case fmt.Stringer:
		return typed.String()
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func scalarInt(value any) any {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int8:
		return int64(typed)
	case int16:
		return int64(typed)
	case int32:
		return int64(typed)
	case int64:
		return typed
	case uint:
		return int64(typed)
	case uint64:
		return int64(typed)
	case float64:
		return int64(typed)
	case float32:
		return int64(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return parsed
		}
		if parsed, err := typed.Float64(); err == nil {
			return int64(parsed)
		}
	case string:
		if parsed, err := strconv.ParseInt(typed, 10, 64); err == nil {
			return parsed
		}
	}
	return nil
}

func scalarFloat(value any) any {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		if parsed, err := typed.Float64(); err == nil {
			return parsed
		}
	case string:
		if parsed, err := strconv.ParseFloat(typed, 64); err == nil {
			return parsed
		}
	}
	return nil
}

func truthyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	default:
		return true
	}
}

func resolveDefault(source any, name string) any {
	if source == nil {
		return nil
	}
	if getter, ok := source.(interface{ GraphQLField(string) (any, bool) }); ok {
		if value, ok := getter.GraphQLField(name); ok {
			return value
		}
	}
	if mapping, ok := source.(map[string]any); ok {
		if value, found := mapping[name]; found {
			return value
		}
		for key, value := range mapping {
			if strings.EqualFold(key, name) {
				return value
			}
		}
		return nil
	}
	rv := reflect.ValueOf(source)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		rt := rv.Type()
		for i := 0; i < rv.NumField(); i++ {
			field := rt.Field(i)
			if field.PkgPath != "" {
				continue
			}
			jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
			if field.Name == name || jsonName == name || strings.EqualFold(field.Name, name) {
				return rv.Field(i).Interface()
			}
		}
	}
	return nil
}

func isNonNull(typ Type) bool {
	_, ok := typ.(*nonNullType)
	return ok
}

func unwrapNonNull(typ Type) Type {
	if nn, ok := typ.(*nonNullType); ok {
		return nn.of
	}
	return typ
}

func pathString(path []any) string {
	parts := make([]string, len(path))
	for i, item := range path {
		parts[i] = fmt.Sprint(item)
	}
	return strings.Join(parts, ".")
}

// ErrNoQuery is returned by the HTTP handler when no query was supplied.
var ErrNoQuery = errors.New("graphql: no query supplied")
