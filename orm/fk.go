package orm

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/errs"
)

// FK is a foreign key to another model. Declare it with the ForeignKey or
// OneToOne field type:
//
//	type Post struct {
//		Model
//		Author FK[User] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
//	}
//
// Saving the owner persists Author.ID. Use SelectRelated to load Author.Value,
// or call Author.Get.
type FK[T any] struct {
	// ID is the primary key of the referenced row.
	ID int64

	// Value holds the referenced object once it has been loaded.
	Value *T
}

// Get returns the referenced object, loading it from the database if needed.
func (f *FK[T]) Get(ctx context.Context) (*T, error) {
	if f.Value != nil {
		return f.Value, nil
	}
	if f.ID == 0 {
		return nil, fmt.Errorf("%w: foreign key is not set", errs.ErrDoesNotExist)
	}
	meta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	value := new(T)
	if err := meta.fetchByPK(ctx, f.ID, reflect.ValueOf(value).Elem(), ""); err != nil {
		return nil, err
	}
	f.Value = value
	return value, nil
}

// Set points the foreign key at item and copies its primary key.
func (f *FK[T]) Set(item *T) error {
	if item == nil {
		f.ID = 0
		f.Value = nil
		return nil
	}
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	f.ID = meta.pkValue(reflect.ValueOf(item).Elem())
	f.Value = item
	return nil
}

// IsSet reports whether the foreign key has a value, either loaded or by ID.
func (f *FK[T]) IsSet() bool {
	return f.ID != 0
}
