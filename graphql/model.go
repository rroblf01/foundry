package graphql

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/rroblf01/foundry/v3/orm"
)

// JSON is a custom scalar for JSONField values.
var JSON Type = &namedType{"JSON"}

// ModelObject builds a GraphQL object type from a registered ORM model. By
// default it exposes every schema field with a lowerCamelCase GraphQL name.
// Field names passed in fieldsFilter restrict and order the exposed fields
// (Go field or GraphQL field names). Foreign keys resolve to their primary-key
// value and many-to-many relations resolve to lists of primary keys; pass a
// custom Resolver via AddField or a schema field with the same name to
// override.
func ModelObject[T any](name string, fieldsFilter ...string) *ObjectType {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		panic(fmt.Sprintf("graphql: %v", err))
	}
	if strings.TrimSpace(name) == "" {
		name = schema.Name
	}
	filter := make(map[string]bool, len(fieldsFilter))
	for _, item := range fieldsFilter {
		filter[strings.ToLower(item)] = true
	}
	object := Object(name)
	for _, field := range schema.Fields {
		graphqlName := graphqlFieldName(field.Name)
		if len(filter) > 0 && !filter[strings.ToLower(field.Name)] && !filter[strings.ToLower(graphqlName)] {
			continue
		}
		goName := field.Name
		typ := graphqlTypeForSchemaField(field)
		resolver := func(ctx context.Context, source any, _ map[string]any, _ ResolveInfo) (any, error) {
			return modelFieldValue(source, goName, field), nil
		}
		object.AddField(Field{Name: graphqlName, Type: typ, Resolve: resolver})
	}
	for _, relation := range schema.ManyToMany {
		graphqlName := graphqlFieldName(relation.Name)
		if len(filter) > 0 && !filter[strings.ToLower(relation.Name)] && !filter[strings.ToLower(graphqlName)] {
			continue
		}
		goName := relation.Name
		target := operationsByTable(relation.TargetTable)
		itemType := ID
		if target != nil {
			if pk, err := modelPrimaryKeyField(target.Schema); err == nil {
				if pk.Type == "UUIDField" || pk.Type == "CharField" || pk.Type == "TextField" {
					itemType = String
				}
			}
		}
		resolver := func(ctx context.Context, source any, _ map[string]any, _ ResolveInfo) (any, error) {
			return modelManyToManyIDs(ctx, source, goName, target)
		}
		object.AddField(Field{Name: graphqlName, Type: List(itemType), Resolve: resolver})
	}
	return object
}

func graphqlTypeForSchemaField(field orm.SchemaField) Type {
	if field.PrimaryKey {
		return ID
	}
	switch field.Type {
	case "BooleanField":
		return Boolean
	case "IntegerField", "BigIntegerField", "SmallIntegerField", "PositiveIntegerField",
		"PositiveSmallIntegerField", "PositiveBigIntegerField", "AutoField", "BigAutoField", "DurationField":
		return Int
	case "FloatField", "DecimalField":
		return Float
	case "JSONField", "ArrayField", "HStoreField", "RangeField":
		return JSON
	case "ForeignKey", "OneToOne":
		target := operationsByTable(field.TargetTable)
		if target != nil {
			if pk, err := modelPrimaryKeyField(target.Schema); err == nil {
				if pk.Type == "UUIDField" || pk.Type == "CharField" || pk.Type == "TextField" {
					return ID
				}
			}
		}
		return ID
	case "ManyToMany":
		return List(ID)
	default:
		return String
	}
}

func graphqlFieldName(name string) string {
	if name == "" {
		return name
	}
	if name == "ID" {
		return "id"
	}
	runes := []rune(name)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func modelFieldValue(source any, goName string, field orm.SchemaField) any {
	if source == nil {
		return nil
	}
	rv := reflect.ValueOf(source)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Map {
		if value, ok := resolveDefault(source, goName).(map[string]any); ok {
			return value
		}
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}
	fieldValue := indirect(rv.FieldByName(goName))
	if !fieldValue.IsValid() {
		return nil
	}
	if field.Type == "ForeignKey" || field.Type == "OneToOne" {
		return relationKey(fieldValue)
	}
	if moment, ok := fieldValue.Interface().(time.Time); ok {
		switch field.Type {
		case "DateField":
			return moment.Format("2006-01-02")
		case "TimeField":
			return moment.Format("15:04:05")
		}
		return moment.Format(time.RFC3339Nano)
	}
	return fieldValue.Interface()
}

// relationKey returns the primary key a relation points at, or nil when unset.
func relationKey(relation reflect.Value) any {
	if relation.Kind() != reflect.Struct {
		return relation.Interface()
	}
	if keys := relation.FieldByName("Keys"); keys.IsValid() && keys.Kind() == reflect.Slice && keys.Len() > 0 {
		parts := make([]any, keys.Len())
		for i := range parts {
			parts[i] = keys.Index(i).Interface()
		}
		if encoded, err := orm.EncodeRelationKey(parts); err == nil {
			return encoded
		}
	}
	if key := relation.FieldByName("Key"); key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
		return key.Interface()
	}
	if id := relation.FieldByName("ID"); id.IsValid() && !id.IsZero() {
		return id.Interface()
	}
	return nil
}

func modelManyToManyIDs(ctx context.Context, source any, goName string, target *orm.Ops) (any, error) {
	if source == nil || target == nil {
		return []any{}, nil
	}
	rv := reflect.ValueOf(source)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return []any{}, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return []any{}, nil
	}
	if !rv.CanAddr() {
		// List items arrive by value; the relation methods need an address.
		addressable := reflect.New(rv.Type()).Elem()
		addressable.Set(rv)
		rv = addressable
	}
	fieldValue := rv.FieldByName(goName)
	if !fieldValue.IsValid() || !fieldValue.CanAddr() {
		return []any{}, nil
	}
	method := fieldValue.Addr().MethodByName("All")
	if !method.IsValid() {
		return []any{}, nil
	}
	result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
	if len(result) != 2 || !result[1].IsNil() || result[0].Kind() != reflect.Slice {
		return []any{}, nil
	}
	pk, err := modelPrimaryKeyField(target.Schema)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, result[0].Len())
	for i := 0; i < result[0].Len(); i++ {
		item := result[0].Index(i)
		for item.Kind() == reflect.Pointer || item.Kind() == reflect.Interface {
			if item.IsNil() {
				break
			}
			item = item.Elem()
		}
		if item.Kind() == reflect.Struct {
			if value := item.FieldByName(pk.Name); value.IsValid() {
				out = append(out, value.Interface())
			}
		}
	}
	return out, nil
}

func modelPrimaryKeyField(schema orm.SchemaModel) (orm.SchemaField, error) {
	var keys []orm.SchemaField
	if len(schema.PrimaryKey) > 0 {
		for _, column := range schema.PrimaryKey {
			for _, field := range schema.Fields {
				if field.Column == column {
					keys = append(keys, field)
					break
				}
			}
		}
	}
	if len(keys) == 0 {
		for _, field := range schema.Fields {
			if field.PrimaryKey {
				keys = append(keys, field)
			}
		}
	}
	if len(keys) == 0 {
		return orm.SchemaField{}, fmt.Errorf("graphql: model %s has no primary key", schema.Name)
	}
	return keys[0], nil
}

func operationsByTable(table string) *orm.Ops {
	for _, ops := range orm.Operations() {
		if ops.Schema.Table == table {
			return ops
		}
	}
	return nil
}
