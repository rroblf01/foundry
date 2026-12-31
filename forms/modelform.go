package forms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/orm"
)

// ModelForm is a form generated from a Foundry model.
type ModelForm[T any] struct {
	// BeforeSave runs after the cleaned data is copied to the model and
	// before it is validated and saved, like code between
	// form.save(commit=False) and obj.save().
	BeforeSave func(ctx context.Context, model *T) error

	*Form
	schema orm.SchemaModel

	relationTargets map[string]*orm.Ops
	m2mFields       map[string]bool
	m2mTargets      map[string]*orm.Ops

	// Storage receives uploaded files. When nil, files.DefaultStorage is
	// used.
	Storage files.Storage

	// UploadTo is the directory prefix used for stored file names.
	UploadTo string
}

// NewModelForm builds a form for T. When include is not empty only the named
// Go fields are included.
func NewModelForm[T any](include ...string) (*ModelForm[T], error) {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(include))
	for _, name := range include {
		allowed[name] = true
	}
	byTable := make(map[string]*orm.Ops)
	for _, ops := range orm.Operations() {
		byTable[ops.Schema.Table] = ops
	}
	var fields []*Field
	relations := make(map[string]*orm.Ops)
	m2m := make(map[string]bool)
	m2mTargets := make(map[string]*orm.Ops)
	for _, schemaField := range schema.Fields {
		if schemaField.PrimaryKey || schemaField.Auto || schemaField.AutoNowAdd || schemaField.AutoNow || !schemaField.Editable {
			continue
		}
		if len(allowed) > 0 && !allowed[schemaField.Name] {
			continue
		}
		required := !schemaField.Null && !schemaField.Blank && !schemaField.HasDefault
		label := fieldLabel(schemaField.VerboseName, schemaField.Name)
		options := []Option{Label(label)}
		if schemaField.HelpText != "" {
			options = append(options, Help(schemaField.HelpText))
		}
		if len(schemaField.Choices) > 0 {
			field := ChoiceField(schemaField.Name, options...)
			for _, choice := range schemaField.Choices {
				field.Choices = append(field.Choices, Choice{Value: choice.Value, Label: choice.Label})
			}
			field.Required = required
			if needsBlankChoice(schemaField) {
				field.EmptyLabel = "---------"
			}
			field.Initial = defaultInitial(schemaField)
			fields = append(fields, field)
			continue
		}
		var field *Field
		switch schemaField.Type {
		case "ForeignKey", "OneToOne":
			target := byTable[schemaField.TargetTable]
			if target == nil {
				return nil, errs.ImproperlyConfigured("forms: no model for relation %s.%s", schema.Name, schemaField.Name)
			}
			field = ModelChoiceField(schemaField.Name, target, options...)
			field.Required = required
			relations[schemaField.Name] = target
		default:
			field = formFieldFor(schemaField)
		}
		if field == nil {
			continue
		}
		if field.Initial == nil {
			field.Initial = defaultInitial(schemaField)
		}
		fields = append(fields, field)
	}
	for _, relation := range schema.ManyToMany {
		if len(allowed) > 0 && !allowed[relation.Name] {
			continue
		}
		target := byTable[relation.TargetTable]
		if target == nil {
			return nil, errs.ImproperlyConfigured("forms: no model for many-to-many %s.%s", schema.Name, relation.Name)
		}
		field := ModelMultipleChoiceField(relation.Name, target, Label(LabelFromName(relation.Name)))
		fields = append(fields, field)
		m2m[relation.Name] = true
		m2mTargets[relation.Name] = target
	}
	if err := addModelValidators[T](fields); err != nil {
		return nil, err
	}
	return &ModelForm[T]{
		Form: New(fields...), schema: schema,
		relationTargets: relations, m2mFields: m2m, m2mTargets: m2mTargets,
	}, nil
}

// needsBlankChoice mirrors Django: a model field with choices offers an empty
// option when it may be blank or has no default to preselect.
func needsBlankChoice(schema orm.SchemaField) bool {
	return schema.Blank || schema.Null || !schema.HasDefault
}

func formFieldFor(schema orm.SchemaField) *Field {
	if !schema.Editable {
		return nil
	}
	label := fieldLabel(schema.VerboseName, schema.Name)
	options := []Option{Label(label)}
	if schema.HelpText != "" {
		options = append(options, Help(schema.HelpText))
	}
	required := !schema.Null && !schema.Blank && !schema.HasDefault
	name := schema.Name
	if len(schema.Choices) > 0 {
		field := ChoiceField(name, options...)
		for _, choice := range schema.Choices {
			field.Choices = append(field.Choices, Choice{Value: choice.Value, Label: choice.Label})
		}
		field.Required = required
		if needsBlankChoice(schema) {
			field.EmptyLabel = "---------"
		}
		return field
	}
	var field *Field
	switch schema.Type {
	case "URLField":
		field = URL(name, options...)
	case "CharField", "SlugField", "UUIDField":
		field = Char(name, options...)
	case "EmailField":
		field = Email(name, options...)
	case "TextField":
		field = Text(name, options...)
	case "IntegerField", "BigIntegerField", "SmallIntegerField",
		"PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField":
		field = Integer(name, options...)
	case "DecimalField", "FloatField":
		field = Float(name, options...)
	case "BooleanField":
		if schema.Null {
			field = NullBooleanField(name, options...)
		} else {
			field = Boolean(name, options...)
		}
	case "DateField":
		field = Date(name, options...)
	case "DateTimeField":
		field = DateTime(name, options...)
	case "TimeField":
		field = Time(name, options...)
	case "DurationField":
		field = Duration(name, options...)
	case "JSONField":
		field = JSON(name, options...)
	case "GenericIPAddressField", "IPAddressField":
		field = IP(name, options...)
	case "FileField":
		field = File(name, options...)
		field.UploadTo = schema.UploadTo
		field.AllowedExtensions = append([]string(nil), schema.Extensions...)
		field.MaxFileSize = schema.MaxFileSize
	case "ImageField":
		field = Image(name, options...)
		field.UploadTo = schema.UploadTo
		field.AllowedExtensions = append([]string(nil), schema.Extensions...)
		field.MaxFileSize = schema.MaxFileSize
		field.MinWidth = schema.MinWidth
		field.MinHeight = schema.MinHeight
		field.MaxWidth = schema.MaxWidth
		field.MaxHeight = schema.MaxHeight
	case "FilePathField", "GeometryField", "PointField", "RasterField":
		field = Char(name, options...)
	default:
		return nil
	}
	// As in Django, an unchecked box is a valid false, not a missing value.
	field.Required = required && schema.Type != "BooleanField"
	if field.Type == TypeNullBoolean {
		field.Required = false
	}
	field.MaxLength = schema.MaxLength
	if validator := formatValidator(schema.Type); validator != nil {
		field.Validators = append(field.Validators, validator)
	}
	return field
}

var (
	slugPattern = regexp.MustCompile(`^[-a-zA-Z0-9_]+$`)
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)
)

// formatValidator enforces the format implied by a model field type. Empty
// values are left to the Required check.
func formatValidator(fieldType string) Validator {
	text := func(valid func(string) bool, message string) Validator {
		return func(value any) error {
			if s, ok := value.(string); ok && s != "" && !valid(s) {
				return errors.New(message)
			}
			return nil
		}
	}
	switch fieldType {
	case "SlugField":
		return text(slugPattern.MatchString, "Enter a valid slug consisting of letters, numbers, underscores or hyphens.")
	case "UUIDField":
		return text(uuidPattern.MatchString, "Enter a valid UUID.")
	case "PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField":
		return func(value any) error {
			number := reflect.ValueOf(value)
			if number.CanInt() && number.Int() < 0 {
				return errors.New("Ensure this value is greater than or equal to 0.")
			}
			return nil
		}
	}
	return nil
}

// addModelValidators runs Meta.Validators while the form is validated, so
// that their messages appear beside the field. Relations and files are only
// checked by Save, once there is a value of the model's type.
func addModelValidators[T any](fields []*Field) error {
	declared, err := orm.FieldValidators[T]()
	if err != nil {
		return err
	}
	for _, field := range fields {
		validation, ok := declared[field.Name]
		switch field.Type {
		case TypeFile, TypeImage, TypeModelChoice, TypeModelMultiple:
			continue
		}
		if ok {
			field.Validators = append(field.Validators, modelValidator(validation))
		}
	}
	return nil
}

func modelValidator(validation orm.FieldValidation) Validator {
	return func(cleaned any) error {
		// As in Django, empty values are not validated.
		if cleaned == nil || cleaned == "" {
			return nil
		}
		value := reflect.New(validation.Type).Elem()
		target := value
		if value.Kind() == reflect.Pointer {
			value.Set(reflect.New(validation.Type.Elem()))
			target = value.Elem()
		}
		if raw, ok := cleaned.(json.RawMessage); ok && target.Kind() != reflect.String {
			if json.Unmarshal(raw, target.Addr().Interface()) != nil {
				return nil
			}
		} else if db.AssignOne(target.Addr().Interface(), cleaned) != nil {
			return nil // Save reports values that do not fit the field.
		}
		for _, validator := range validation.Validators {
			if err := validator(value.Interface()); err != nil {
				return err
			}
		}
		return nil
	}
}

// attachValidation puts the messages of a validation error on the form.
// Fields the form does not have become non-field errors.
func (f *ModelForm[T]) attachValidation(err error) {
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		return
	}
	for _, message := range validation.Messages() {
		f.AddError(translate(f.ctx, message))
	}
	for name, messages := range validation.FieldMessages() {
		for _, message := range messages {
			if f.field(name) == nil {
				f.AddError(translate(f.ctx, message))
				continue
			}
			f.AddFieldError(name, translate(f.ctx, message))
		}
	}
}

// Schema returns the model schema used to build the form.
func (f *ModelForm[T]) Schema() orm.SchemaModel { return f.schema }

// Save validates the form, copies the cleaned values into model and saves it.
func (f *ModelForm[T]) Save(ctx context.Context, model *T) error {
	if model == nil {
		return errs.ImproperlyConfigured("forms: Save needs a model instance")
	}
	if !f.IsValid() {
		validation := &errs.ValidationError{}
		for field, messages := range f.Errors() {
			for _, message := range messages {
				validation.Add(field, "%s", message)
			}
		}
		return validation
	}
	fileFields := make(map[string]bool, len(f.schema.Fields))
	for _, field := range f.schema.Fields {
		if field.Type == "FileField" || field.Type == "ImageField" {
			fileFields[field.Name] = true
		}
	}
	storage := f.Storage
	if storage == nil {
		storage = files.DefaultStorage
	}
	// A decimal kept in a string field takes the submitted digits: going
	// through float64 would lose precision and trailing zeros.
	decimals := make(map[string]bool)
	for _, field := range f.schema.Fields {
		if field.Type == "DecimalField" {
			decimals[field.Name] = true
		}
	}
	nullable := make(map[string]bool)
	for _, field := range f.schema.Fields {
		if field.Null {
			nullable[field.Name] = true
		}
	}
	value := reflect.ValueOf(model).Elem()
	for name, cleaned := range f.CleanedData() {
		if f.m2mFields[name] {
			continue
		}
		// An emptied optional field is NULL, as in Django. A field that was
		// not submitted keeps its value, and so does a file field.
		if cleaned == nil || cleaned == "" && nullable[name] {
			target := value.FieldByName(name)
			if nullable[name] && !fileFields[name] && f.submitted(name) && target.IsValid() && target.CanSet() {
				target.SetZero()
			}
			continue
		}
		if targetOps := f.relationTargets[name]; targetOps != nil {
			relation := value.FieldByName(name)
			if !relation.IsValid() {
				continue
			}
			if err := assignRelationObject(relation, cleaned, targetOps); err != nil {
				return fmt.Errorf("forms: assign relation %s: %w", name, err)
			}
			continue
		}
		if fileFields[name] {
			uploaded, ok := cleaned.(*files.UploadedFile)
			if !ok {
				continue
			}
			if storage == nil {
				return fmt.Errorf("forms: no file storage configured for %s", name)
			}
			prefix := f.UploadTo
			if formField := f.field(name); formField != nil && formField.UploadTo != "" {
				prefix = formField.UploadTo
			}
			stored, err := uploaded.Save(storage, path.Join(prefix, uploaded.Filename))
			if err != nil {
				return fmt.Errorf("forms: save %s: %w", name, err)
			}
			cleaned = stored
		}
		target := value.FieldByName(name)
		if !target.IsValid() || !target.CanSet() {
			continue
		}
		if decimals[name] && isStringField(target.Type()) {
			raw := strings.TrimSpace(f.Value(name))
			if _, err := strconv.ParseFloat(raw, 64); err == nil {
				cleaned = raw
			}
		}
		if raw, ok := cleaned.(json.RawMessage); ok && target.Kind() != reflect.String &&
			!(target.Kind() == reflect.Slice && target.Type().Elem().Kind() == reflect.Uint8) {
			target.SetZero()
			if err := json.Unmarshal(raw, target.Addr().Interface()); err != nil {
				return fmt.Errorf("forms: assign %s: %w", name, err)
			}
			continue
		}
		if err := db.AssignOne(target.Addr().Interface(), cleaned); err != nil {
			return fmt.Errorf("forms: assign %s: %w", name, err)
		}
	}
	if f.BeforeSave != nil {
		if err := f.BeforeSave(ctx, model); err != nil {
			f.attachValidation(err)
			return err
		}
	}
	if err := orm.Validate(ctx, model); err != nil {
		f.attachValidation(err)
		return err
	}
	if err := orm.Save(ctx, model); err != nil {
		if errors.Is(err, errs.ErrIntegrity) {
			f.AddError(translate(f.ctx, "A record with these unique values already exists."))
			validation := &errs.ValidationError{}
			for field, messages := range f.Errors() {
				for _, message := range messages {
					validation.Add(field, "%s", message)
				}
			}
			return validation
		}
		return err
	}
	return f.SaveM2M(ctx, model)
}

// SetInitialModel loads FK and M2M initial values from a model instance. Admin
// edit forms use it so unmodified relations are not lost.
func (f *ModelForm[T]) SetInitialModel(ctx context.Context, model any) error {
	typed, ok := model.(*T)
	if !ok {
		return errs.ImproperlyConfigured("forms: unexpected model type %T", model)
	}
	value := reflect.ValueOf(typed).Elem()
	for _, schemaField := range f.schema.Fields {
		if schemaField.PrimaryKey || schemaField.Type == "ForeignKey" || schemaField.Type == "OneToOne" {
			continue
		}
		if f.field(schemaField.Name) == nil {
			continue
		}
		target := value.FieldByName(schemaField.Name)
		if target.IsValid() {
			f.field(schemaField.Name).Initial = derefInitial(target.Interface())
		}
	}
	for name := range f.relationTargets {
		target := value.FieldByName(name)
		if !target.IsValid() {
			continue
		}
		key := target.FieldByName("Key")
		if key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
			f.field(name).Initial = key.Interface()
			continue
		}
		id := target.FieldByName("ID")
		if id.IsValid() && id.Int() != 0 {
			f.field(name).Initial = id.Int()
		}
	}
	for name := range f.m2mFields {
		target := value.FieldByName(name)
		if !target.IsValid() || !target.CanAddr() {
			continue
		}
		method := target.Addr().MethodByName("All")
		if !method.IsValid() {
			continue
		}
		result := method.Call([]reflect.Value{reflect.ValueOf(ctx)})
		if len(result) != 2 || !result[1].IsNil() || result[0].Kind() != reflect.Slice {
			continue
		}
		targetOps := f.m2mTargets[name]
		if targetOps == nil {
			continue
		}
		ids := make([]string, 0, result[0].Len())
		for i := 0; i < result[0].Len(); i++ {
			item := result[0].Index(i)
			if item.Kind() == reflect.Pointer {
				if item.IsNil() {
					continue
				}
				item = item.Elem()
			}
			key := modelPrimaryKey(item, targetOps)
			if key != nil {
				ids = append(ids, fmt.Sprint(key))
			}
		}
		f.field(name).Initial = ids
	}
	return nil
}

func modelPrimaryKey(value reflect.Value, ops *orm.Ops) any {
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	var fields []orm.SchemaField
	if len(ops.Schema.PrimaryKey) > 0 {
		for _, column := range ops.Schema.PrimaryKey {
			for _, field := range ops.Schema.Fields {
				if field.Column == column {
					fields = append(fields, field)
					break
				}
			}
		}
	} else {
		for _, field := range ops.Schema.Fields {
			if field.PrimaryKey {
				fields = append(fields, field)
			}
		}
	}
	if len(fields) != 1 {
		return nil
	}
	target := value.FieldByName(fields[0].Name)
	if !target.IsValid() {
		return nil
	}
	return target.Interface()
}

// SaveM2M replaces the selected many-to-many values on model. Save calls it
// automatically after saving the object.
func (f *ModelForm[T]) SaveM2M(ctx context.Context, model *T) error {
	if model == nil {
		return errs.ImproperlyConfigured("forms: SaveM2M needs a model instance")
	}
	value := reflect.ValueOf(model).Elem()
	cleaned := f.CleanedData()
	for name := range f.m2mFields {
		target := value.FieldByName(name)
		if !target.IsValid() || !target.CanAddr() {
			continue
		}
		clear := target.Addr().MethodByName("Clear")
		if clear.IsValid() {
			result := clear.Call([]reflect.Value{reflect.ValueOf(ctx)})
			if len(result) == 1 && !result[0].IsNil() {
				return result[0].Interface().(error)
			}
		}
		selected, _ := cleaned[name].([]any)
		if len(selected) == 0 {
			continue
		}
		add := target.Addr().MethodByName("Add")
		if !add.IsValid() {
			continue
		}
		args := []reflect.Value{reflect.ValueOf(ctx)}
		for _, item := range selected {
			args = append(args, reflect.ValueOf(item))
		}
		result := add.Call(args)
		if len(result) == 1 && !result[0].IsNil() {
			return result[0].Interface().(error)
		}
	}
	return nil
}

func assignRelationObject(target reflect.Value, object any, ops *orm.Ops) error {
	if target.CanAddr() {
		method := target.Addr().MethodByName("Set")
		if method.IsValid() && object != nil && reflect.TypeOf(object).AssignableTo(method.Type().In(0)) {
			result := method.Call([]reflect.Value{reflect.ValueOf(object)})
			if len(result) == 1 && !result[0].IsNil() {
				return result[0].Interface().(error)
			}
			return nil
		}
	}
	pkFields := make([]orm.SchemaField, 0, 1)
	for _, field := range ops.Schema.Fields {
		if field.PrimaryKey {
			pkFields = append(pkFields, field)
		}
	}
	if len(ops.Schema.PrimaryKey) > 0 {
		pkFields = pkFields[:0]
		for _, column := range ops.Schema.PrimaryKey {
			for _, field := range ops.Schema.Fields {
				if field.Column == column {
					pkFields = append(pkFields, field)
					break
				}
			}
		}
	}
	if len(pkFields) == 0 {
		return errs.ImproperlyConfigured("forms: relation target has no primary key")
	}
	if len(pkFields) > 1 {
		keys := make([]any, 0, len(pkFields))
		value := reflect.ValueOf(object)
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return nil
			}
			value = value.Elem()
		}
		for _, field := range pkFields {
			pk := value.FieldByName(field.Name)
			if !pk.IsValid() {
				return errs.ImproperlyConfigured("forms: relation object has no primary key")
			}
			keys = append(keys, pk.Interface())
		}
		encoded, err := orm.EncodeRelationKey(keys)
		if err != nil {
			return err
		}
		if stored := target.FieldByName("Keys"); stored.IsValid() && stored.CanSet() {
			stored.Set(reflect.ValueOf(keys))
		}
		if stored := target.FieldByName("Key"); stored.IsValid() && stored.CanSet() {
			stored.Set(reflect.ValueOf(encoded))
		}
		if stored := target.FieldByName("Value"); stored.IsValid() && stored.CanSet() {
			stored.Set(reflect.ValueOf(object))
		}
		return nil
	}
	value := reflect.ValueOf(object)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	pk := value.FieldByName(pkFields[0].Name)
	if !pk.IsValid() {
		return errs.ImproperlyConfigured("forms: relation object has no primary key")
	}
	key := pk.Interface()
	if id := target.FieldByName("ID"); id.IsValid() && id.CanSet() {
		if numeric, ok := key.(int64); ok {
			id.SetInt(numeric)
			return nil
		}
		if numeric, ok := key.(int); ok {
			id.SetInt(int64(numeric))
			return nil
		}
	}
	if stored := target.FieldByName("Key"); stored.IsValid() && stored.CanSet() {
		stored.Set(reflect.ValueOf(key))
	}
	return nil
}

func isStringField(kind reflect.Type) bool {
	if kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	return kind.Kind() == reflect.String
}

// submitted reports whether the request carried the field.
func (f *ModelForm[T]) submitted(name string) bool {
	field := f.field(name)
	if field == nil {
		return false
	}
	for _, input := range field.inputNames() {
		if f.lookup(f.values, input) != nil {
			return true
		}
	}
	return false
}

// defaultInitial is the value an unbound model form shows for a field with a
// default, as in Django. Defaults computed by the database are not known.
func defaultInitial(field orm.SchemaField) any {
	if !field.HasDefault {
		return nil
	}
	switch reflect.ValueOf(field.Default).Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int64, reflect.Float64:
		return field.Default
	}
	return nil
}
