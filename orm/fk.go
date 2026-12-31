package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
)

// FK is a foreign key to another model. Declare it with the ForeignKey or
// OneToOne field type:
//
//	type Post struct {
//		Model
//		Author FK[User] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
//	}
//
// Saving the owner persists Author.ID (or Author.Key for a non-integer primary
// key). Use SelectRelated to load Author.Value, or call Author.Get.
type FK[T any] struct {
	// ID is the primary key of the referenced row when it is an integer.
	ID int64

	// Key holds the primary key of the referenced row for non-integer primary
	// keys such as strings or UUIDs.
	Key any

	// Value holds the referenced object once it has been loaded.
	Value *T

	// Keys holds the composite primary key tuple when the target model uses a
	// composite primary key. For single-column keys ID/Key are used.
	Keys []any
}

// Get returns the referenced object, loading it from the database if needed.
func (f *FK[T]) Get(ctx context.Context) (*T, error) {
	if f.Value != nil {
		return f.Value, nil
	}
	meta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	var keys []any
	if len(meta.PK) > 1 {
		keys = append([]any(nil), f.Keys...)
		if len(keys) == 0 && f.Key != nil {
			if raw, ok := f.Key.(string); ok {
				if decoded, decodeErr := DecodeRelationKey(raw); decodeErr == nil {
					keys = decoded
				}
			}
		}
		if len(keys) != len(meta.PK) {
			return nil, fmt.Errorf("%w: foreign key is not set", errs.ErrDoesNotExist)
		}
		if err := coerceCompositeKeys(meta, keys); err != nil {
			return nil, err
		}
	} else {
		key := f.key()
		if key == nil {
			return nil, fmt.Errorf("%w: foreign key is not set", errs.ErrDoesNotExist)
		}
		keys = []any{key}
	}
	value := new(T)
	if err := meta.fetchByPKValues(ctx, keys, reflect.ValueOf(value).Elem(), ""); err != nil {
		return nil, err
	}
	f.Value = value
	return value, nil
}

// TemplateRelated lets templates follow the relation: {{ post.Author.Name }}.
// An unset key, or one whose row is gone, is no object.
func (f *FK[T]) TemplateRelated(ctx context.Context) (any, error) {
	if f.Value != nil {
		return f.Value, nil
	}
	if !f.IsSet() {
		return nil, nil
	}
	value, err := f.Get(ctx)
	if errors.Is(err, errs.ErrDoesNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return value, nil
}

// Set points the foreign key at item and copies its primary key.
func (f *FK[T]) Set(item *T) error {
	if item == nil {
		f.ID = 0
		f.Key = nil
		f.Keys = nil
		f.Value = nil
		return nil
	}
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	keys := meta.pkValues(reflect.ValueOf(item).Elem())
	if len(keys) != len(meta.PK) || pkIsZeroTuple(keys) {
		return errs.ImproperlyConfigured("foundry: save the related object before setting the foreign key")
	}
	if len(meta.PK) > 1 {
		if err := coerceCompositeKeys(meta, keys); err != nil {
			return err
		}
		encoded, err := EncodeRelationKey(keys)
		if err != nil {
			return err
		}
		f.ID = 0
		f.Keys = append([]any(nil), keys...)
		f.Key = encoded
		f.Value = item
		return nil
	}
	f.setKey(keys[0])
	f.Value = item
	return nil
}

// IsSet reports whether the foreign key has a value, either loaded or by ID.
func (f *FK[T]) IsSet() bool {
	if len(f.Keys) > 0 {
		return !pkIsZeroTuple(f.Keys)
	}
	if text, ok := f.Key.(string); ok && strings.HasPrefix(strings.TrimSpace(text), "[") {
		if keys, err := DecodeRelationKey(text); err == nil && len(keys) > 0 {
			return !pkIsZeroTuple(keys)
		}
	}
	return f.key() != nil
}

// fkFieldKey reads the key stored in a reflect.Value of an FK field.
func fkFieldKey(fk reflect.Value) any {
	if keys := fk.FieldByName("Keys"); keys.IsValid() && keys.Kind() == reflect.Slice && !keys.IsNil() && keys.Len() > 0 {
		out := make([]any, keys.Len())
		for i := range out {
			out[i] = keys.Index(i).Interface()
		}
		return out
	}
	if key := fk.FieldByName("Key"); key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
		return key.Interface()
	}
	if id := fk.FieldByName("ID"); id.IsValid() && id.Kind() == reflect.Int64 {
		if value := id.Int(); value != 0 {
			return value
		}
	}
	return nil
}

func (f *FK[T]) key() any {
	if f.Key != nil && !zeroKey(f.Key) {
		return f.Key
	}
	if f.ID != 0 {
		return f.ID
	}
	return nil
}

func (f *FK[T]) setKey(key any) {
	if id, ok := keyInt64(key); ok {
		f.ID = id
		f.Key = nil
		return
	}
	f.ID = 0
	f.Key = key
}
