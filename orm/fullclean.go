package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
)

// FullClean validates a model like Django's full_clean: required (non-blank)
// values, choices, max_length, field validators, the model's Validate hook and
// unique_for_*, and unique fields, unique_together and unique constraints
// over fields, which it looks up in the database. As in Django, Save and Create
// do not call it.
//
// model must be a pointer. Failures are reported as *errs.ValidationError.
// Zero numbers and false are valid values, not blanks.
func FullClean(ctx context.Context, model any) error {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return err
	}
	validation := &errs.ValidationError{}
	failed := make(map[string]bool)
	add := func(field, format string, args ...any) {
		validation.Add(field, format, args...)
		failed[field] = true
	}
	for _, field := range meta.Fields {
		if field.PrimaryKey || field.Auto || field.AutoNow || field.AutoNowAdd || !field.Editable {
			continue
		}
		target := fieldAt(value, field.Index)
		if field.Relation == ForeignKey || field.Relation == OneToOne {
			if !field.Blank && !field.Null && keyIsZero(fkFieldKey(target)) {
				add(field.GoName, "This field cannot be blank.")
			}
			continue
		}
		if target.Kind() == reflect.Pointer {
			if target.IsNil() {
				if !field.Blank && !field.HasDefault {
					add(field.GoName, "This field cannot be blank.")
				}
				continue
			}
			target = target.Elem()
		}
		stamp, isTime := target.Interface().(time.Time)
		if target.Kind() == reflect.String && target.String() == "" || isTime && stamp.IsZero() {
			if !field.Blank && !field.HasDefault {
				add(field.GoName, "This field cannot be blank.")
			}
			continue
		}
		if len(field.Choices) > 0 {
			current := fmt.Sprint(target.Interface())
			if !slices.ContainsFunc(field.Choices, func(c Choice) bool { return c.Value == current }) {
				add(field.GoName, "Value %q is not a valid choice.", current)
			}
		}
	}
	merge := func(err error) error {
		var other *errs.ValidationError
		if !errors.As(err, &other) {
			return err
		}
		for field, messages := range other.FieldMessages() {
			// A field already reported as blank needs no second complaint.
			if failed[field] {
				continue
			}
			for _, message := range messages {
				validation.Add(field, "%s", message)
			}
		}
		for _, message := range other.Messages() {
			validation.Add("", "%s", message)
		}
		return nil
	}
	for _, check := range []func() error{
		func() error { return meta.validate(value) },
		func() error { return Validate(ctx, model) },
	} {
		if err := check(); err != nil {
			if err := merge(err); err != nil {
				return err
			}
		}
	}
	if err := meta.validateUnique(ctx, value, failed, validation); err != nil {
		return err
	}
	if validation.Len() > 0 {
		return validation
	}
	return nil
}

// Display returns the label of a field's current choice, like Django's
// get_FOO_display. Without a matching choice it returns the value itself.
//
//	func (p Post) StatusDisplay() string { return orm.Display(&p, "Status") }
func Display(model any, fieldName string) string {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return ""
	}
	field := meta.FieldFor(fieldName)
	if field == nil {
		return ""
	}
	target := fieldAt(value, field.Index)
	if target.Kind() == reflect.Pointer {
		if target.IsNil() {
			return ""
		}
		target = target.Elem()
	}
	current := fmt.Sprint(target.Interface())
	for _, choice := range field.Choices {
		if choice.Value == current {
			return choice.Label
		}
	}
	return current
}

// validateUnique reports the values already taken by another row, like
// Django's validate_unique. Constraints over fields that are invalid already,
// and conditional or expression constraints, are left to the database.
func (m *ModelMeta) validateUnique(ctx context.Context, value reflect.Value, failed map[string]bool, validation *errs.ValidationError) error {
	ops := opsForType(m.GoType)
	if ops == nil {
		return nil
	}
	constraints := m.uniqueConstraints()
	for _, declared := range m.Constraints {
		if declared.To != "" || declared.Check != "" || declared.Condition != "" || len(declared.Fields) == 0 {
			continue
		}
		fields := make([]*Field, 0, len(declared.Fields))
		for _, name := range declared.Fields {
			if field := m.FieldFor(name); field != nil && field.Generated == "" {
				fields = append(fields, field)
			}
		}
		if len(fields) == len(declared.Fields) {
			constraints = append(constraints, uniqueConstraint{fields: fields})
		}
	}
	own := m.pkValues(value)
	for _, constraint := range constraints {
		if slices.ContainsFunc(constraint.fields, func(f *Field) bool { return failed[f.GoName] }) {
			continue
		}
		parts, ok, err := constraintValues(m, value, constraint)
		if err != nil {
			return err
		}
		if !ok {
			continue // NULL values are never duplicates
		}
		query := ops.NewQuery()
		for _, part := range parts {
			query = query.Filter(part.name, part.value)
		}
		if !pkIsZeroTuple(own) {
			for i, field := range m.PK {
				query = query.Exclude(field.GoName, own[i])
			}
		}
		exists, err := query.Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		model := m.GoType.Name()
		if len(parts) == 1 {
			validation.Add(parts[0].name, "%s with this %s already exists.", model, parts[0].name)
		} else {
			validation.Add("", "%s with this %s already exists.", model, describeConstraint(parts))
		}
	}
	return nil
}
