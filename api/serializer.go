// Package api provides JSON serializers, view sets, routing, authentication
// and OpenAPI generation for Foundry models.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
)

// FieldInfo describes one serialized field.
type FieldInfo struct {
	Name     string
	GoName   string
	Type     string
	Required bool
	ReadOnly bool
	Null     bool
}

// ValidationError reports field-level validation failures.
type ValidationError struct {
	Errors map[string][]string
}

func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "api: validation failed"
	}
	parts := make([]string, 0, len(e.Errors))
	for field, messages := range e.Errors {
		parts = append(parts, field+": "+strings.Join(messages, ", "))
	}
	return "api: validation failed: " + strings.Join(parts, "; ")
}

// Serializer maps a model to and from JSON-friendly maps.
type Serializer[T any] struct {
	schema  orm.SchemaModel
	fields  []orm.SchemaField
	byName  map[string]orm.SchemaField
	jsonOf  map[string]string
	include map[string]bool
	// nested holds the relations opted into nested writes, by Go field name.
	nested map[string]NestedWrite
}

// NewSerializer creates a serializer. With no field names it exposes every
// editable field plus the primary key. Names may be Go fields (Title) or JSON
// names (title).
func NewSerializer[T any](fields ...string) (*Serializer[T], error) {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	include := make(map[string]bool, len(fields))
	for _, name := range fields {
		include[normalize(name)] = true
	}
	s := &Serializer[T]{
		schema:  schema,
		byName:  make(map[string]orm.SchemaField),
		jsonOf:  make(map[string]string),
		include: include,
	}
	for _, field := range schema.Fields {
		jsonName := fieldJSONName(field.Name)
		s.jsonOf[field.Name] = jsonName
		s.byName[normalize(field.Name)] = field
		s.byName[normalize(jsonName)] = field
		if len(include) == 0 || include[normalize(field.Name)] || include[normalize(jsonName)] {
			s.fields = append(s.fields, field)
		}
	}
	for _, relation := range schema.ManyToMany {
		jsonName := fieldJSONName(relation.Name)
		field := orm.SchemaField{
			Name:        relation.Name,
			Type:        "ManyToMany",
			Editable:    true,
			Blank:       true,
			TargetTable: relation.TargetTable,
		}
		s.jsonOf[field.Name] = jsonName
		s.byName[normalize(field.Name)] = field
		s.byName[normalize(jsonName)] = field
		if len(include) == 0 || include[normalize(field.Name)] || include[normalize(jsonName)] {
			s.fields = append(s.fields, field)
		}
	}
	return s, nil
}

// Fields returns the serialized field metadata.
func (s *Serializer[T]) Fields() []FieldInfo {
	out := make([]FieldInfo, 0, len(s.fields))
	for _, field := range s.fields {
		out = append(out, FieldInfo{
			Name:     s.jsonOf[field.Name],
			GoName:   field.Name,
			Type:     field.Type,
			Required: !field.PrimaryKey && !field.Auto && !field.AutoNow && !field.AutoNowAdd && !field.Null && !field.Blank && !field.HasDefault,
			ReadOnly: field.PrimaryKey || field.Auto || field.AutoNow || field.AutoNowAdd || !field.Editable,
			Null:     field.Null,
		})
	}
	return out
}

// Serialize converts a model to a JSON-friendly map. Many-to-many fields are
// returned as a list of related primary keys using a background context; use
// SerializeWithContext to supply request cancellation and tenant context.
func (s *Serializer[T]) Serialize(model *T) map[string]any {
	return s.SerializeWithContext(context.Background(), model)
}

// SerializeWithContext is Serialize using ctx for many-to-many lookups.
func (s *Serializer[T]) SerializeWithContext(ctx context.Context, model *T) map[string]any {
	out := make(map[string]any, len(s.fields))
	if model == nil {
		return out
	}
	value := reflect.ValueOf(model).Elem()
	for _, field := range s.fields {
		if field.Type == "ManyToMany" {
			out[s.jsonOf[field.Name]] = s.serializeM2M(ctx, value, field)
			continue
		}
		out[s.jsonOf[field.Name]] = serializeValue(value, field)
	}
	return out
}

// SerializeMany converts a slice of models.
func (s *Serializer[T]) SerializeMany(models []T) []map[string]any {
	return s.SerializeManyWithContext(context.Background(), models)
}

// SerializeManyWithContext converts a slice of models using ctx for
// many-to-many lookups.
func (s *Serializer[T]) SerializeManyWithContext(ctx context.Context, models []T) []map[string]any {
	out := make([]map[string]any, 0, len(models))
	for i := range models {
		out = append(out, s.SerializeWithContext(ctx, &models[i]))
	}
	return out
}

func (s *Serializer[T]) serializeM2M(ctx context.Context, value reflect.Value, field orm.SchemaField) []any {
	out := []any{}
	fieldValue := value.FieldByName(field.Name)
	if !fieldValue.IsValid() || !fieldValue.CanAddr() {
		return out
	}
	method := fieldValue.Addr().MethodByName("All")
	if !method.IsValid() {
		return out
	}
	result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
	if len(result) != 2 || !result[1].IsNil() || result[0].Kind() != reflect.Slice {
		return out
	}
	target := operationsByTable(field.TargetTable)
	if target == nil {
		return out
	}
	pkField, err := primaryKeyField(target.Schema)
	if err != nil {
		return out
	}
	for i := 0; i < result[0].Len(); i++ {
		item := result[0].Index(i)
		if item.Kind() == reflect.Pointer {
			if item.IsNil() {
				continue
			}
			item = item.Elem()
		}
		if pk := item.FieldByName(pkField.Name); pk.IsValid() {
			out = append(out, pk.Interface())
		}
	}
	return out
}

// Save validates input and creates or updates a model. When existing is not
// nil only the fields present in input are validated and written; every other
// field keeps its value, whether the request is a PUT or a PATCH. Fields that
// are not part of the serializer are never written.
func (s *Serializer[T]) Save(ctx context.Context, input map[string]any, existing *T, _ bool) (*T, error) {
	return s.SaveWithFiles(ctx, input, nil, existing)
}

// SaveWithFiles is Save with uploaded files bound to FileField/ImageField
// fields. uploaded maps field names to files parsed from a multipart request.
//
// A JSON object sent for a relation is accepted only when the relation is part
// of the serializer. An object holding nothing but the primary key refers to an
// existing row; creating or updating the related row requires AllowNested. The
// nested rows are written in the same transaction as the parent.
func (s *Serializer[T]) SaveWithFiles(ctx context.Context, input map[string]any, uploaded map[string][]*files.UploadedFile, existing *T) (*T, error) {
	if !hasNestedRelations(input, s.schema) {
		return s.saveWithFiles(ctx, input, uploaded, existing)
	}
	var result *T
	err := orm.Atomic(ctx, func(txCtx context.Context) error {
		resolved, err := resolveNestedInput(txCtx, input, s.schema, s.nestedRules(), 0)
		if err != nil {
			return err
		}
		result, err = s.saveWithFiles(txCtx, resolved, uploaded, existing)
		return err
	})
	return result, err
}

// writableField reports whether clients may set field.
func writableField(field orm.SchemaField) bool {
	return !field.PrimaryKey && !field.Auto && !field.AutoNow && !field.AutoNowAdd && field.Editable
}

// formFields returns the model fields the form must bind for one write: the
// writable serializer fields, limited on updates to those the request sends.
// On create it also lists the required fields the serializer leaves out, so
// that they are reported instead of being stored empty.
func (s *Serializer[T]) formFields(input map[string]any, uploaded map[string][]*files.UploadedFile, creating bool) []string {
	withUpload := make(map[string]bool, len(uploaded))
	for name := range uploaded {
		if field, ok := s.byName[normalize(name)]; ok {
			withUpload[field.Name] = true
		}
	}
	names := make([]string, 0, len(s.fields))
	exposed := make(map[string]bool, len(s.fields))
	for _, field := range s.fields {
		exposed[field.Name] = true
		if !writableField(field) {
			continue
		}
		if !creating && !withUpload[field.Name] {
			if _, ok := lookupInput(input, field.Name, s.jsonOf[field.Name]); !ok {
				continue
			}
		}
		names = append(names, field.Name)
	}
	if creating {
		for _, field := range s.schema.Fields {
			if exposed[field.Name] || !writableField(field) || field.Null || field.Blank || field.HasDefault || field.Type == "BooleanField" {
				continue
			}
			names = append(names, field.Name)
		}
	}
	if len(names) == 0 {
		// An empty include list means "every field" to NewModelForm.
		names = append(names, "")
	}
	return names
}

func (s *Serializer[T]) saveWithFiles(ctx context.Context, input map[string]any, uploaded map[string][]*files.UploadedFile, existing *T) (*T, error) {
	form, err := forms.NewModelForm[T](s.formFields(input, uploaded, existing == nil)...)
	if err != nil {
		return nil, err
	}
	defer form.Close()
	form.SetContext(ctx)
	if existing != nil {
		if err := form.SetInitialModel(ctx, existing); err != nil {
			return nil, err
		}
	}
	model := existing
	if model == nil {
		model = new(T)
	}
	values := make(url.Values)
	// documents are the structured fields the form layer has no widget for.
	var documents []func()
	documentErrors := make(map[string][]string)
	for _, field := range s.fields {
		if !writableField(field) {
			continue
		}
		jsonName := s.jsonOf[field.Name]
		raw, ok := lookupInput(input, field.Name, jsonName)
		if !ok {
			continue
		}
		if isDocumentType(field.Type) {
			target := reflect.ValueOf(model).Elem().FieldByName(field.Name)
			if !target.IsValid() || !target.CanSet() {
				continue
			}
			decoded, err := decodeDocument(target.Type(), raw)
			if err != nil {
				documentErrors[jsonName] = []string{"Enter a valid value."}
				continue
			}
			documents = append(documents, func() { target.Set(decoded) })
			continue
		}
		compositeRelation := (field.Type == "ForeignKey" || field.Type == "OneToOne") && len(field.TargetColumns) > 1
		if compositeRelation {
			if raw == nil || raw == "" {
				values[field.Name] = []string{""}
				continue
			}
			var keys []any
			switch typed := raw.(type) {
			case []any:
				keys = typed
			case []string:
				keys = make([]any, len(typed))
				for i := range typed {
					keys[i] = typed[i]
				}
			case string:
				values[field.Name] = []string{typed}
				continue
			default:
				keys = []any{typed}
			}
			encoded, err := orm.EncodeRelationKey(keys)
			if err != nil {
				return nil, &ValidationError{Errors: map[string][]string{jsonName: {"invalid relation key"}}}
			}
			values[field.Name] = []string{encoded}
			continue
		}
		for _, item := range flattenValue(raw) {
			values[field.Name] = append(values[field.Name], scalarString(item))
		}
	}
	form.Bind(values)
	if len(uploaded) > 0 {
		filesByName := make(map[string][]*files.UploadedFile, len(uploaded))
		for name, list := range uploaded {
			fieldName := name
			if field, ok := s.byName[normalize(name)]; ok {
				fieldName = field.Name
			}
			filesByName[fieldName] = append(filesByName[fieldName], list...)
		}
		form.BindFiles(filesByName)
	}
	if !form.IsValid() || len(documentErrors) > 0 {
		failures := make(map[string][]string)
		for name, messages := range form.Errors() {
			failures[name] = messages
		}
		for name, messages := range documentErrors {
			failures[name] = messages
		}
		return nil, &ValidationError{Errors: failures}
	}
	for _, assign := range documents {
		assign()
	}
	if err := form.Save(ctx, model); err != nil {
		var validation *errs.ValidationError
		if errors.As(err, &validation) {
			// Model validation can reject a field the form did not bind.
			if failures := form.Errors(); len(failures) > 0 {
				return nil, &ValidationError{Errors: failures}
			}
			return nil, fromModelValidation(validation)
		}
		return nil, err
	}
	return model, nil
}

func fromModelValidation(validation *errs.ValidationError) *ValidationError {
	converted := &ValidationError{Errors: map[string][]string{}}
	for field, messages := range validation.FieldMessages() {
		converted.Errors[field] = append(converted.Errors[field], messages...)
	}
	for _, message := range validation.Messages() {
		converted.Errors["non_field_errors"] = append(converted.Errors["non_field_errors"], message)
	}
	return converted
}

func isDocumentType(kind string) bool {
	switch kind {
	case "JSONField", "ArrayField", "HStoreField":
		return true
	}
	return false
}

// decodeDocument converts a request value to the Go type of a JSON, array or
// hstore field. Text, as sent by forms, is parsed as JSON unless the field
// stores text.
func decodeDocument(typ reflect.Type, raw any) (reflect.Value, error) {
	if raw == nil {
		return reflect.Zero(typ), nil
	}
	if text, ok := raw.(string); ok {
		switch {
		case typ.Kind() == reflect.String:
			return reflect.ValueOf(text).Convert(typ), nil
		case typ.Kind() == reflect.Interface:
		case text == "":
			return reflect.Zero(typ), nil
		default:
			raw = json.RawMessage(text)
		}
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return reflect.Value{}, err
	}
	switch {
	case typ.Kind() == reflect.String:
		return reflect.ValueOf(string(encoded)).Convert(typ), nil
	case typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.Uint8:
		return reflect.ValueOf(encoded).Convert(typ), nil
	}
	target := reflect.New(typ)
	if err := json.Unmarshal(encoded, target.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return target.Elem(), nil
}

func lookupInput(input map[string]any, names ...string) (any, bool) {
	for _, name := range names {
		if value, ok := input[name]; ok {
			return value, true
		}
	}
	for key, value := range input {
		for _, name := range names {
			if strings.EqualFold(key, name) {
				return value, true
			}
		}
	}
	return nil, false
}

func flattenValue(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []string:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = typed[i]
		}
		return out
	case nil:
		return []any{""}
	default:
		return []any{typed}
	}
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "on"
		}
		return ""
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case time.Time:
		return typed.Format(time.RFC3339Nano)
	case map[string]any:
		for _, key := range []string{"id", "ID"} {
			if id, ok := typed[key]; ok {
				return scalarString(id)
			}
		}
		return fmt.Sprint(typed)
	default:
		return fmt.Sprint(typed)
	}
}

// cursorValue writes a stored value the way filters parse it.
func cursorValue(value reflect.Value, field orm.SchemaField) string {
	stored := value.FieldByName(field.Name)
	for stored.IsValid() && stored.Kind() == reflect.Pointer {
		stored = stored.Elem()
	}
	if stored.IsValid() && stored.CanInterface() {
		if moment, ok := stored.Interface().(time.Time); ok {
			switch {
			case moment.IsZero():
				return ""
			case field.Type == "DateField":
				return moment.Format("2006-01-02")
			case field.Type == "TimeField":
				return moment.Format("15:04:05")
			}
		}
	}
	return scalarString(serializeValue(value, field))
}

func serializeValue(value reflect.Value, field orm.SchemaField) any {
	fieldValue := value.FieldByName(field.Name)
	if !fieldValue.IsValid() {
		return nil
	}
	if field.Type == "ForeignKey" || field.Type == "OneToOne" {
		if len(field.TargetColumns) > 1 {
			if keys := fieldValue.FieldByName("Keys"); keys.IsValid() && keys.Kind() == reflect.Slice && keys.Len() > 0 {
				out := make([]any, keys.Len())
				for i := range out {
					out[i] = keys.Index(i).Interface()
				}
				return out
			}
			if key := fieldValue.FieldByName("Key"); key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
				if text, ok := key.Interface().(string); ok {
					if keys, err := orm.DecodeRelationKey(text); err == nil {
						return keys
					}
				}
				return key.Interface()
			}
			return nil
		}
		if key := fieldValue.FieldByName("Key"); key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
			return key.Interface()
		}
		if id := fieldValue.FieldByName("ID"); id.IsValid() && id.Kind() == reflect.Int64 {
			return id.Int()
		}
	}
	// Dates and times of day are written without the part they lack.
	if layout := map[string]string{"DateField": "2006-01-02", "TimeField": "15:04:05.999999"}[field.Type]; layout != "" {
		if value := reflect.Indirect(fieldValue); value.IsValid() {
			if moment, ok := value.Interface().(time.Time); ok {
				return moment.Format(layout)
			}
		}
	}
	return serializeReflect(fieldValue)
}

func serializeReflect(value reflect.Value) any {
	if !value.IsValid() {
		return nil
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		return serializeReflect(value.Elem())
	}
	if value.CanInterface() {
		raw := value.Interface()
		if typed, ok := raw.(time.Time); ok {
			return typed.Format(time.RFC3339Nano)
		}
		switch value.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return value.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return value.Uint()
		case reflect.Float32, reflect.Float64:
			return value.Float()
		case reflect.Bool:
			return value.Bool()
		case reflect.String:
			return value.String()
		case reflect.Slice:
			if value.Type().Elem().Kind() == reflect.Uint8 {
				return value.Bytes()
			}
		}
		return raw
	}
	return nil
}

func serializeScalar(value reflect.Value) string {
	return scalarString(serializeReflect(value))
}

func fieldJSONName(name string) string {
	runes := []rune(name)
	var builder strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 {
				previous := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(previous) || unicode.IsDigit(previous) || (unicode.IsUpper(previous) && nextLower) {
					builder.WriteByte('_')
				}
			}
			builder.WriteRune(unicode.ToLower(r))
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func normalize(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", ""))
}

// ModelName returns the registered Go model name.
func (s *Serializer[T]) ModelName() string { return s.schema.Name }
