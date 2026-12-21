// Package graphql implements a dependency-free GraphQL execution subset:
// query/mutation operations, variables, aliases, arguments, fragments,
// directives, custom resolvers and an HTTP handler. It is designed for
// embedding in Foundry APIs without third-party modules.
package graphql

import (
	"context"
	"fmt"
	"strings"
)

// Type describes a GraphQL type. Named scalar/object types are values created
// with String, Int, Float, Boolean, ID, Object, List or NonNull.
type Type interface {
	String() string
	typeMarker()
}

type namedType struct {
	name string
}

func (t *namedType) String() string { return t.name }
func (t *namedType) typeMarker()    {}

type listType struct {
	of Type
}

func (t *listType) String() string { return "[" + t.of.String() + "]" }
func (t *listType) typeMarker()    {}

type nonNullType struct {
	of Type
}

func (t *nonNullType) String() string { return t.of.String() + "!" }
func (t *nonNullType) typeMarker()    {}

// Built-in scalar types.
var (
	String  Type = &namedType{"String"}
	Int     Type = &namedType{"Int"}
	Float   Type = &namedType{"Float"}
	Boolean Type = &namedType{"Boolean"}
	ID      Type = &namedType{"ID"}
)

// List wraps a type in a GraphQL list.
func List(of Type) Type { return &listType{of: of} }

// NonNull marks a type as non-nullable.
func NonNull(of Type) Type { return &nonNullType{of: of} }

// Argument declares a field argument.
type Argument struct {
	Name         string
	Type         Type
	DefaultValue any
	Description  string
}

// Resolver resolves a field. source is the parent value (nil for root
// fields), args contains coerced argument values, and info carries request
// metadata.
type Resolver func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error)

// ResolveInfo carries execution metadata for a field.
type ResolveInfo struct {
	FieldName  string
	Path       []any
	Variables  map[string]any
	Operation  string
	ParentType string
}

// Field is a field on an ObjectType.
type Field struct {
	Name        string
	Description string
	Type        Type
	Args        []Argument
	Resolve     Resolver
	// Deprecated is surfaced in descriptions and introspection.
	Deprecated bool
}

// ObjectType is a named GraphQL object type.
type ObjectType struct {
	Name        string
	Description string
	Fields      []Field
	fieldIndex  map[string]Field
}

func (o *ObjectType) String() string { return o.Name }
func (o *ObjectType) typeMarker()    {}

// Object creates an object type. Fields may also be added with AddField.
func Object(name string, fields ...Field) *ObjectType {
	object := &ObjectType{Name: name, Fields: append([]Field(nil), fields...)}
	object.reindex()
	return object
}

// AddField appends a field to the object type.
func (o *ObjectType) AddField(field Field) *ObjectType {
	o.Fields = append(o.Fields, field)
	o.reindex()
	return o
}

func (o *ObjectType) reindex() {
	o.fieldIndex = make(map[string]Field, len(o.Fields))
	for _, field := range o.Fields {
		o.fieldIndex[field.Name] = field
	}
}

// Lookup returns a field by name.
func (o *ObjectType) Lookup(name string) (Field, bool) {
	if o == nil {
		return Field{}, false
	}
	if o.fieldIndex == nil {
		o.reindex()
	}
	field, ok := o.fieldIndex[name]
	return field, ok
}

// Schema holds root query and mutation types.
type Schema struct {
	Query        *ObjectType
	Mutation     *ObjectType
	Types        map[string]*ObjectType
	Descriptions map[string]string
}

// NewSchema creates a schema with empty root types.
func NewSchema() *Schema {
	query := Object("Query")
	mutation := Object("Mutation")
	schema := &Schema{
		Query:        query,
		Mutation:     mutation,
		Types:        map[string]*ObjectType{"Query": query, "Mutation": mutation},
		Descriptions: make(map[string]string),
	}
	return schema
}

// RegisterType registers a named object type for type-condition matching.
func (s *Schema) RegisterType(object *ObjectType) *Schema {
	if object == nil {
		return s
	}
	if object.fieldIndex == nil {
		object.reindex()
	}
	if s.Types == nil {
		s.Types = make(map[string]*ObjectType)
	}
	s.Types[object.Name] = object
	return s
}

// QueryField registers a root query field.
func (s *Schema) QueryField(name string, typ Type, resolve Resolver, args ...Argument) *Schema {
	s.Query.AddField(Field{Name: name, Type: typ, Resolve: resolve, Args: args})
	return s
}

// MutationField registers a root mutation field.
func (s *Schema) MutationField(name string, typ Type, resolve Resolver, args ...Argument) *Schema {
	s.Mutation.AddField(Field{Name: name, Type: typ, Resolve: resolve, Args: args})
	return s
}

// FieldError is a GraphQL error entry with a path.
type FieldError struct {
	Message string `json:"message"`
	Path    []any  `json:"path,omitempty"`
}

// Result is the GraphQL response payload.
type Result struct {
	Data   any          `json:"data"`
	Errors []FieldError `json:"errors,omitempty"`
}

// Error implements error when Errors is non-empty.
func (r *Result) Error() string {
	if len(r.Errors) == 0 {
		return ""
	}
	parts := make([]string, 0, len(r.Errors))
	for _, item := range r.Errors {
		parts = append(parts, item.Message)
	}
	return strings.Join(parts, "; ")
}

// ParseError reports a query syntax error.
type ParseError struct {
	Message  string
	Position int
}

func (e *ParseError) Error() string {
	if e.Position > 0 {
		return fmt.Sprintf("graphql: %s at position %d", e.Message, e.Position)
	}
	return "graphql: " + e.Message
}
