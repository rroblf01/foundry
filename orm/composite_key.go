package orm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
)

// EncodeRelationKey renders a composite primary key tuple as the canonical
// JSON value stored in a composite relation column.
func EncodeRelationKey(keys []any) (string, error) {
	if len(keys) == 0 {
		return "", errs.ImproperlyConfigured("foundry: composite relation key is empty")
	}
	normalized := make([]any, len(keys))
	for i, key := range keys {
		normalized[i] = normalizeCompositeKeyValue(key)
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", fmt.Errorf("foundry: encode composite relation key: %w", err)
	}
	return string(encoded), nil
}

// DecodeRelationKey parses a canonical composite relation key.
func DecodeRelationKey(text string) ([]any, error) {
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var decoded []any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, errs.ImproperlyConfigured("foundry: invalid composite relation key %q: %v", text, err)
	}
	for i, value := range decoded {
		decoded[i] = normalizeCompositeKeyValue(value)
	}
	return decoded, nil
}

func normalizeCompositeKeyValue(value any) any {
	if value == nil {
		return nil
	}
	if number, ok := value.(json.Number); ok {
		if parsed, err := number.Int64(); err == nil {
			return parsed
		}
		if parsed, err := number.Float64(); err == nil {
			return parsed
		}
		return number.String()
	}
	if stamp, ok := value.(time.Time); ok {
		return stamp.UTC().Format(time.RFC3339Nano)
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		// Keep unsigned values representable in the same JSON encoding.
		if rv.Uint() <= uint64(^uint64(0)>>1) {
			return int64(rv.Uint())
		}
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return normalizeCompositeKeyValue(rv.Elem().Interface())
	default:
		return value
	}
}

// ParseRelationKeyValue converts a user-supplied relation value (a JSON key
// string, []any, []string, a model pointer, a model value, or a FK struct)
// into a composite key tuple.
func ParseRelationKeyValue(meta *ModelMeta, value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	switch typed := value.(type) {
	case []any:
		return normalizeCompositeKeys(typed), nil
	case []string:
		keys := make([]any, len(typed))
		for i := range typed {
			keys[i] = typed[i]
		}
		return normalizeCompositeKeys(keys), nil
	case string:
		return DecodeRelationKey(typed)
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, nil
		}
		if meta != nil && rv.Type().Elem() == meta.GoType {
			keys := meta.pkValues(rv.Elem())
			if err := coerceCompositeKeys(meta, keys); err != nil {
				return nil, err
			}
			return keys, nil
		}
		if _, ok := lookupMeta(rv.Type()); ok {
			targetMeta, err := metaForType(rv.Type())
			if err == nil && len(targetMeta.PK) > 1 {
				keys := targetMeta.pkValues(rv.Elem())
				if err := coerceCompositeKeys(targetMeta, keys); err != nil {
					return nil, err
				}
				return keys, nil
			}
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		keysField := rv.FieldByName("Keys")
		if keysField.IsValid() && keysField.Kind() == reflect.Slice && !keysField.IsNil() && keysField.Len() > 0 {
			keys := make([]any, keysField.Len())
			for i := range keys {
				keys[i] = keysField.Index(i).Interface()
			}
			if meta != nil {
				if err := coerceCompositeKeys(meta, keys); err != nil {
					return nil, err
				}
			}
			return keys, nil
		}
		keyField := rv.FieldByName("Key")
		if keyField.IsValid() && keyField.Kind() == reflect.Interface && !keyField.IsNil() {
			switch raw := keyField.Interface().(type) {
			case string:
				if keys, err := DecodeRelationKey(raw); err == nil {
					if meta != nil {
						if err := coerceCompositeKeys(meta, keys); err != nil {
							return nil, err
						}
					}
					return keys, nil
				}
			case []any:
				return raw, nil
			}
		}
	}
	return nil, errs.ImproperlyConfigured("foundry: relation filter expects a composite key or model, got %T", value)
}

func normalizeCompositeKeys(keys []any) []any {
	out := make([]any, len(keys))
	for i, key := range keys {
		out[i] = normalizeCompositeKeyValue(key)
	}
	return out
}

func coerceCompositeKeys(meta *ModelMeta, keys []any) error {
	if meta == nil || len(keys) != len(meta.PK) {
		return errs.ImproperlyConfigured("foundry: relation expects %d composite key values", len(meta.PK))
	}
	for i, field := range meta.PK {
		value, err := meta.coerceFieldKey(field, keys[i])
		if err != nil {
			return err
		}
		keys[i] = value
	}
	return nil
}

func (m *ModelMeta) coerceFieldKey(field *Field, key any) (any, error) {
	switch field.GoType.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		id, ok := keyInt64(key)
		if !ok {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s primary key component %s expects an integer, got %T", m.GoType.Name(), field.GoName, key)
		}
		return id, nil
	case reflect.String:
		text, ok := key.(string)
		if !ok {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s primary key component %s expects a string, got %T", m.GoType.Name(), field.GoName, key)
		}
		return text, nil
	}
	return key, nil
}

// FKKeys extracts the composite key tuple stored in an FK[T] reflect.Value.
func FKKeys(fk reflect.Value) ([]any, error) {
	if !fk.IsValid() {
		return nil, nil
	}
	keysField := fk.FieldByName("Keys")
	if keysField.IsValid() && keysField.Kind() == reflect.Slice && !keysField.IsNil() && keysField.Len() > 0 {
		keys := make([]any, keysField.Len())
		for i := range keys {
			keys[i] = keysField.Index(i).Interface()
		}
		return keys, nil
	}
	keyField := fk.FieldByName("Key")
	if keyField.IsValid() && keyField.Kind() == reflect.Interface && !keyField.IsNil() {
		switch raw := keyField.Interface().(type) {
		case string:
			if keys, err := DecodeRelationKey(raw); err == nil {
				return keys, nil
			}
		case []any:
			return append([]any(nil), raw...), nil
		}
	}
	return nil, nil
}

// FetchByPK loads the first object matching the given composite or single
// primary key with runtime model metadata (used by reflective forms/admin).
func FetchByPK(ctx context.Context, ops *Ops, keys ...any) (any, error) {
	if ops == nil {
		return nil, errs.ImproperlyConfigured("foundry: FetchByPK needs a model")
	}
	var meta *ModelMeta
	for _, candidate := range Operations() {
		if candidate.Table == ops.Table {
			if found, ok := lookupTableMeta(candidate); ok {
				meta = found
				break
			}
		}
	}
	if meta == nil {
		// Look up by Go type from NewModel.
		model := ops.NewModel()
		if model == nil {
			return nil, errs.ImproperlyConfigured("foundry: model %s is not registered", ops.Name)
		}
		var err error
		meta, err = metaForType(reflect.TypeOf(model).Elem())
		if err != nil {
			return nil, err
		}
	}
	destination := reflect.New(meta.GoType)
	if err := meta.fetchByPKValues(ctx, keys, destination.Elem(), ""); err != nil {
		return nil, err
	}
	return destination.Interface(), nil
}
