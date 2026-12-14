package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/rroblf01/foundry/v2/errs"
)

// Validate runs field validators and unique_for_date/month/year checks. It is
// called by ModelForm before saving; ORM Save/Create intentionally do not
// validate automatically, mirroring Django's save vs full_clean split.
func Validate(ctx context.Context, model any) error {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return err
	}
	validation := &errs.ValidationError{}
	if hook, ok := value.Addr().Interface().(interface{ Validate(context.Context) error }); ok {
		if err := hook.Validate(ctx); err != nil {
			var modelValidation *errs.ValidationError
			if errors.As(err, &modelValidation) {
				for field, messages := range modelValidation.FieldMessages() {
					for _, message := range messages {
						validation.Add(field, "%s", message)
					}
				}
				for _, message := range modelValidation.Messages() {
					validation.Add("", "%s", message)
				}
			} else {
				validation.Add("", "%s", err.Error())
			}
		}
	}
	for _, field := range meta.Fields {
		fieldValue := value.FieldByIndex(field.Index)
		for _, validator := range field.Validators {
			if fieldValue.Kind() == reflect.Pointer && fieldValue.IsNil() {
				continue
			}
			if err := validator(fieldValue.Interface()); err != nil {
				validation.Add(field.GoName, "%s", err.Error())
				break
			}
		}
	}
	if err := validateUniqueFor(ctx, value, meta, validation); err != nil {
		return err
	}
	if len(validation.Messages())+len(validation.FieldMessages()) > 0 {
		return validation
	}
	return nil
}

func validateUniqueFor(ctx context.Context, value reflect.Value, meta *ModelMeta, validation *errs.ValidationError) error {
	ops := opsForType(value.Type())
	if ops == nil {
		return nil
	}
	pkName := "ID"
	if len(meta.PK) > 0 {
		pkName = meta.PK[0].GoName
	}
	pkValue := value.FieldByIndex(meta.PK[0].Index)
	for _, field := range meta.Fields {
		if field.UniqueForDate == "" && field.UniqueForMonth == "" && field.UniqueForYear == "" {
			continue
		}
		fieldValue := value.FieldByIndex(field.Index)
		if fieldValue.Kind() == reflect.Pointer {
			if fieldValue.IsNil() {
				continue
			}
			fieldValue = fieldValue.Elem()
		}
		if fieldValue.IsZero() {
			continue
		}
		checks := []struct {
			name   string
			part   string
			column string
		}{
			{field.UniqueForDate, "date", field.UniqueForDate},
			{field.UniqueForMonth, "month", field.UniqueForMonth},
			{field.UniqueForYear, "year", field.UniqueForYear},
		}
		for _, check := range checks {
			if check.name == "" {
				continue
			}
			dateField := meta.FieldFor(check.name)
			if dateField == nil {
				return fmt.Errorf("foundry: %s.%s unique_for references unknown field %q",
					meta.GoType.Name(), field.GoName, check.name)
			}
			dateValue := value.FieldByIndex(dateField.Index)
			if dateValue.Kind() == reflect.Pointer {
				if dateValue.IsNil() {
					continue
				}
				dateValue = dateValue.Elem()
			}
			stamp, ok := dateValue.Interface().(time.Time)
			if !ok || stamp.IsZero() {
				continue
			}
			query := ops.NewQuery().Filter(field.GoName, fieldValue.Interface())
			if check.part == "date" {
				query = query.Filter(dateField.GoName+"__year", stamp.Year())
				query = query.Filter(dateField.GoName+"__month", int(stamp.Month()))
				query = query.Filter(dateField.GoName+"__day", stamp.Day())
			} else {
				query = query.Filter(dateField.GoName+"__"+check.part, datePart(stamp, check.part))
			}
			if !pkValue.IsZero() {
				query = query.Exclude(pkName, pkValue.Interface())
			}
			count, err := query.Count(ctx)
			if err != nil {
				return err
			}
			if count > 0 {
				validation.Add(field.GoName, "%s must be unique for %s.", field.GoName, check.name)
			}
		}
	}
	return nil
}

func datePart(value time.Time, part string) int {
	switch part {
	case "date":
		return value.Day()
	case "month":
		return int(value.Month())
	case "year":
		return value.Year()
	}
	return 0
}
