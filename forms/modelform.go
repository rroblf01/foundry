package forms

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
)

// ModelForm is a form generated from a Foundry model.
type ModelForm[T any] struct {
	*Form
	schema orm.SchemaModel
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
	var fields []*Field
	for _, schemaField := range schema.Fields {
		if schemaField.PrimaryKey || schemaField.Auto || schemaField.AutoNowAdd || schemaField.AutoNow {
			continue
		}
		if len(allowed) > 0 && !allowed[schemaField.Name] {
			continue
		}
		field := formFieldFor(schemaField)
		if field == nil {
			continue
		}
		fields = append(fields, field)
	}
	return &ModelForm[T]{Form: New(fields...), schema: schema}, nil
}

func formFieldFor(schema orm.SchemaField) *Field {
	options := []Option{Label(schema.Name)}
	required := !schema.Null && !schema.Blank && !schema.HasDefault
	name := schema.Name
	var field *Field
	switch schema.Type {
	case "CharField", "SlugField", "URLField", "UUIDField":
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
		field = Boolean(name, options...)
	case "DateField":
		field = Date(name, options...)
	case "DateTimeField":
		field = DateTime(name, options...)
	default:
		return nil
	}
	field.Required = required
	field.MaxLength = schema.MaxLength
	return field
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
	value := reflect.ValueOf(model).Elem()
	for name, cleaned := range f.CleanedData() {
		if cleaned == nil {
			continue
		}
		target := value.FieldByName(name)
		if !target.IsValid() || !target.CanSet() {
			continue
		}
		if err := db.AssignOne(target.Addr().Interface(), cleaned); err != nil {
			return fmt.Errorf("forms: assign %s: %w", name, err)
		}
	}
	return orm.Save(ctx, model)
}
