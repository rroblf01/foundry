package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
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
	if err := checkFragmentCycles(fragments); err != nil {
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
		declared:  make(map[string]bool, len(op.variables)),
	}
	for _, def := range op.variables {
		executor.declared[def.Name] = true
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
	declared  map[string]bool
	operation string
	ctx       context.Context
	errors    []FieldError
	fields    int
	steps     int
	// aborted stops the whole execution: the query is over budget or its
	// context ended.
	aborted bool
}

const (
	maxGraphQLNesting    = 64
	maxGraphQLFields     = 100000
	maxGraphQLSelections = 500000
	maxGraphQLErrors     = 100
)

func (e *executionContext) addError(path []any, message string) {
	if len(e.errors) >= maxGraphQLErrors {
		return
	}
	e.errors = append(e.errors, FieldError{Message: message, Path: append([]any(nil), path...)})
}

func (e *executionContext) abort(path []any, message string) {
	if e.aborted {
		return
	}
	e.aborted = true
	// The reason must be reported even when the error list is already full.
	if len(e.errors) >= maxGraphQLErrors {
		e.errors = e.errors[:maxGraphQLErrors-1]
	}
	e.addError(path, message)
}

func (e *executionContext) alive(path []any) bool {
	if !e.aborted && e.ctx != nil {
		if err := e.ctx.Err(); err != nil {
			e.abort(path, "Query was cancelled: "+err.Error())
		}
	}
	return !e.aborted
}

// checkFragmentCycles rejects fragments that spread themselves, which would
// otherwise expand without end.
func checkFragmentCycles(fragments map[string]*fragment) error {
	const visiting, done = 1, 2
	state := make(map[string]int, len(fragments))
	var visit func(name string) error
	var walk func(selections []selection) error
	walk = func(selections []selection) error {
		for _, item := range selections {
			var err error
			switch {
			case item.fragment != "":
				err = visit(item.fragment)
			case item.inline != nil:
				err = walk(item.inline.selection)
			case item.field != nil:
				err = walk(item.field.selection)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	visit = func(name string) error {
		frag, ok := fragments[name]
		if !ok || state[name] == done {
			return nil
		}
		if state[name] == visiting {
			return fmt.Errorf("Cannot spread fragment %q within itself.", name)
		}
		state[name] = visiting
		if err := walk(frag.Selection); err != nil {
			return err
		}
		state[name] = done
		return nil
	}
	for name := range fragments {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

// collectedField is every selection that writes one response key.
type collectedField struct {
	key       string
	field     *fieldSelection
	selection []selection
}

type fieldSet struct {
	fields  []*collectedField
	byKey   map[string]*collectedField
	visited map[string]bool
}

// collectFields flattens fragments and merges selections of the same key.
func (e *executionContext) collectFields(object *ObjectType, selections []selection, path []any, depth int, set *fieldSet) {
	if depth > maxGraphQLNesting {
		e.abort(path, "Query nesting is too deep.")
		return
	}
	for _, item := range selections {
		if e.aborted {
			return
		}
		e.steps++
		if e.steps > maxGraphQLSelections {
			e.abort(path, "Query is too complex.")
			return
		}
		if item.fragment != "" {
			if !e.directivesAllow(item.directives) || set.visited[item.fragment] {
				continue
			}
			frag, ok := e.fragments[item.fragment]
			if !ok {
				e.addError(path, fmt.Sprintf("Unknown fragment %q.", item.fragment))
				continue
			}
			set.visited[item.fragment] = true
			if e.typeMatches(object, frag.TypeCondition) {
				e.collectFields(object, frag.Selection, path, depth+1, set)
			}
			continue
		}
		if item.inline != nil {
			if e.directivesAllow(item.inline.directives) && e.typeMatches(object, item.inline.typeCondition) {
				e.collectFields(object, item.inline.selection, path, depth+1, set)
			}
			continue
		}
		fieldSel := item.field
		if fieldSel == nil || !e.directivesAllow(fieldSel.directives) {
			continue
		}
		key := fieldSel.name
		if fieldSel.alias != "" {
			key = fieldSel.alias
		}
		existing, ok := set.byKey[key]
		if !ok {
			existing = &collectedField{key: key, field: fieldSel}
			set.byKey[key] = existing
			set.fields = append(set.fields, existing)
		} else if existing.field.name != fieldSel.name || !reflect.DeepEqual(existing.field.args, fieldSel.args) {
			e.addError(path, fmt.Sprintf("Fields %q conflict because they select different fields or arguments.", key))
			continue
		}
		existing.selection = append(existing.selection, fieldSel.selection...)
	}
}

// executeSelectionSet returns failed when a non-null field could not be
// produced, so that the object itself must become null.
func (e *executionContext) executeSelectionSet(object *ObjectType, source any, selections []selection, path []any, depth int) (map[string]any, bool) {
	if depth > maxGraphQLNesting {
		e.addError(path, "Query nesting is too deep.")
		return nil, true
	}
	if !e.alive(path) {
		return nil, true
	}
	set := &fieldSet{byKey: make(map[string]*collectedField), visited: make(map[string]bool)}
	e.collectFields(object, selections, path, depth, set)
	out := make(map[string]any, len(set.fields))
	for _, collected := range set.fields {
		fieldSel, key := collected.field, collected.key
		fieldPath := append(append([]any(nil), path...), key)
		if !e.alive(fieldPath) {
			return nil, true
		}
		e.fields++
		if e.fields > maxGraphQLFields {
			e.abort(fieldPath, "Query is too complex.")
			return nil, true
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
		var value any
		args, err := e.resolveArguments(field, fieldSel.args)
		if err == nil {
			info := ResolveInfo{
				FieldName:  field.Name,
				Path:       fieldPath,
				Variables:  e.variables,
				Operation:  e.operation,
				ParentType: object.Name,
			}
			if field.Resolve != nil {
				value, err = field.Resolve(e.ctx, source, args, info)
			} else {
				value = resolveDefault(source, field.Name)
			}
		}
		if err != nil {
			e.addError(fieldPath, err.Error())
			if isNonNull(field.Type) {
				return nil, true
			}
			out[key] = nil
			continue
		}
		completed, failed := e.completeValue(field.Type, value, collected.selection, fieldPath, depth)
		if failed || e.aborted {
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
		if ok && e.unsetVariable(raw) {
			ok = false
		}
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

// unsetVariable reports whether v is a declared variable the request left out.
func (e *executionContext) unsetVariable(v value) bool {
	if v.kind != valueVariable || !e.declared[v.text] {
		return false
	}
	_, ok := e.variables[v.text]
	return !ok
}

func (e *executionContext) evalValue(v value) (any, error) {
	switch v.kind {
	case valueNull:
		return nil, nil
	case valueVariable:
		if e.unsetVariable(v) {
			return nil, nil
		}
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
			if e.unsetVariable(item) {
				continue
			}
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
		if !ok && !def.HasDefault && !isNonNull(def.Type) {
			// Left out: arguments using it fall back to their own default.
			continue
		}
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

// completeValue converts a resolved value to the shape of typ. failed means an
// error was reported and typ is non-null, so the parent must become null.
func (e *executionContext) completeValue(typ Type, value any, selections []selection, path []any, depth int) (any, bool) {
	if isNil(value) {
		if isNonNull(typ) {
			e.addError(path, fmt.Sprintf("Cannot return null for non-nullable field at %s.", pathString(path)))
			return nil, true
		}
		return nil, false
	}
	completed, ok := e.completeNonNil(unwrapNonNull(typ), value, selections, path, depth)
	if !ok {
		return nil, isNonNull(typ)
	}
	return completed, false
}

// completeNonNil returns false when the value cannot be produced.
func (e *executionContext) completeNonNil(typ Type, value any, selections []selection, path []any, depth int) (any, bool) {
	if list, ok := typ.(*listType); ok {
		rv := indirect(reflect.ValueOf(value))
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			e.addError(path, "Expected list value.")
			return nil, false
		}
		out := make([]any, 0, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			if !e.alive(path) {
				return nil, false
			}
			itemPath := append(append([]any(nil), path...), i)
			item, failed := e.completeValue(list.of, rv.Index(i).Interface(), selections, itemPath, depth)
			if failed || e.aborted {
				return nil, false
			}
			out = append(out, item)
		}
		return out, true
	}
	typeName := ""
	var object *ObjectType
	switch typed := typ.(type) {
	case *namedType:
		typeName = typed.name
		object = e.schema.Types[typeName]
	case *ObjectType:
		object = typed
		typeName = typed.Name
	}
	if object != nil {
		rv := indirect(reflect.ValueOf(value))
		if rv.Kind() == reflect.Map || rv.Kind() == reflect.Struct {
			completed, failed := e.executeSelectionSet(object, value, selections, path, depth+1)
			return completed, !failed
		}
		e.addError(path, fmt.Sprintf("Expected object value for type %s.", object.Name))
		return nil, false
	}
	if _, stringer := value.(fmt.Stringer); !stringer {
		value = indirect(reflect.ValueOf(value)).Interface()
	}
	switch typeName {
	case "String", "ID":
		return scalarString(value), true
	case "Int":
		return scalarInt(value), true
	case "Float":
		return scalarFloat(value), true
	case "Boolean":
		if b, ok := value.(bool); ok {
			return b, true
		}
		return truthyValue(value), true
	default:
		return value, true
	}
}

// indirect follows pointers and interfaces; a nil one yields an invalid Value.
func indirect(rv reflect.Value) reflect.Value {
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	return rv
}

func isNil(value any) bool {
	return value == nil || !indirect(reflect.ValueOf(value)).IsValid()
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case *time.Time:
		return typed.Format(time.RFC3339Nano)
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
	default:
		// Named numeric types such as time.Duration.
		switch rv := reflect.ValueOf(value); {
		case rv.CanInt():
			return rv.Int()
		case rv.CanUint():
			return int64(rv.Uint())
		case rv.CanFloat():
			return int64(rv.Float())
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
	default:
		switch rv := reflect.ValueOf(value); {
		case rv.CanInt():
			return float64(rv.Int())
		case rv.CanUint():
			return float64(rv.Uint())
		case rv.CanFloat():
			return rv.Float()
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
