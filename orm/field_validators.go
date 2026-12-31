package orm

import "reflect"

// FieldValidation is what Meta.Validators declares for one field.
type FieldValidation struct {
	// Type is the Go type of the struct field.
	Type       reflect.Type
	Validators []Validator
}

// FieldValidators returns the fields of T that have Meta.Validators, keyed by
// Go field name. ModelForm runs them while validating the form.
func FieldValidators[T any]() (map[string]FieldValidation, error) {
	meta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	out := make(map[string]FieldValidation)
	for _, field := range meta.Fields {
		if len(field.Validators) == 0 {
			continue
		}
		structField, ok := meta.GoType.FieldByName(field.GoName)
		if !ok {
			continue
		}
		out[field.GoName] = FieldValidation{Type: structField.Type, Validators: append([]Validator(nil), field.Validators...)}
	}
	return out, nil
}
