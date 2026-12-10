package forms

import (
	"context"
	"fmt"
	"net/http"
	"reflect"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
)

// NestedFormSet is a formset that can be attached to an inline form. It is
// bound and rendered by the parent InlineFormSet.
type NestedFormSet interface {
	BindRequest(*http.Request) error
	IsValid() bool
	SaveForParent(ctx context.Context, parentID int64) error
	AsDiv() string
}

type nestedFormSet struct {
	index int
	set   NestedFormSet
}

// InlineFormSet is a ModelFormSet whose rows belong to a parent object. It
// supports nested inline formsets, one or more levels deep.
type InlineFormSet[T any] struct {
	*ModelFormSet[T]

	// ParentField is the Go field holding the parent foreign key.
	ParentField string

	nested []nestedFormSet
}

// NewInlineFormSet creates an inline formset. When include is empty every
// scalar/M2M field except the parent foreign key is editable.
func NewInlineFormSet[T any](parentField, prefix string, count int, include ...string) (*InlineFormSet[T], error) {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	names := append([]string(nil), include...)
	if len(names) == 0 {
		for _, field := range schema.Fields {
			if field.PrimaryKey || field.Auto || field.Name == parentField || field.AutoNowAdd || field.AutoNow {
				continue
			}
			if field.Type == "ForeignKey" || field.Type == "OneToOne" {
				// Relation fields still need explicit values, but the parent
				// FK itself is filled by the inline.
				names = append(names, field.Name)
				continue
			}
			names = append(names, field.Name)
		}
		for _, relation := range schema.ManyToMany {
			names = append(names, relation.Name)
		}
	} else {
		filtered := names[:0]
		for _, name := range names {
			if name != parentField {
				filtered = append(filtered, name)
			}
		}
		names = filtered
	}
	models, err := NewModelFormSet[T](prefix, count, names...)
	if err != nil {
		return nil, err
	}
	return &InlineFormSet[T]{ModelFormSet: models, ParentField: parentField}, nil
}

// AddNested attaches a nested formset to the inline form at index.
func (fs *InlineFormSet[T]) AddNested(index int, nested NestedFormSet) {
	fs.nested = append(fs.nested, nestedFormSet{index: index, set: nested})
}

// BindRequest binds the inline and every nested formset.
func (fs *InlineFormSet[T]) BindRequest(r *http.Request) error {
	if err := fs.ModelFormSet.BindRequest(r); err != nil {
		return err
	}
	for _, nested := range fs.nested {
		if err := nested.set.BindRequest(r); err != nil {
			return err
		}
	}
	return nil
}

// IsValid validates the inline and all nested formsets.
func (fs *InlineFormSet[T]) IsValid() bool {
	if !fs.ModelFormSet.IsValid() {
		return false
	}
	for _, nested := range fs.nested {
		if !nested.set.IsValid() {
			return false
		}
	}
	return true
}

// SaveForParent saves all non-deleted children with the parent foreign key and
// then saves every nested formset using the corresponding child ID.
func (fs *InlineFormSet[T]) SaveForParent(ctx context.Context, parentID int64) error {
	if fs.ParentField == "" {
		return errs.ImproperlyConfigured("forms: inline formset has no parent field")
	}
	if !fs.IsValid() {
		validation := &errs.ValidationError{}
		for _, message := range fs.ManagementErrors() {
			validation.Add("", "%s", message)
		}
		for _, form := range fs.Forms() {
			for field, messages := range form.Errors() {
				for _, message := range messages {
					validation.Add(field, "%s", message)
				}
			}
		}
		return validation
	}
	fs.Prepare = func(model *T) {
		setInlineForeignKey(model, fs.ParentField, parentID)
	}
	if _, err := fs.ModelFormSet.Save(ctx); err != nil {
		return err
	}
	for _, nested := range fs.nested {
		child := fs.SavedAt(nested.index)
		if child == nil {
			continue
		}
		id := inlineModelID(child)
		if id == 0 {
			return fmt.Errorf("forms: inline child has no primary key")
		}
		if err := nested.set.SaveForParent(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// AsDiv renders the inline and nested formsets.
func (fs *InlineFormSet[T]) AsDiv() string {
	return fs.ModelFormSet.AsDivWith(func(index int) string {
		var out string
		for _, nested := range fs.nested {
			if nested.index == index {
				out += nested.set.AsDiv()
			}
		}
		return out
	})
}

func setInlineForeignKey(model any, field string, parentID int64) {
	value := reflect.ValueOf(model)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	target := value.FieldByName(field)
	if !target.IsValid() {
		return
	}
	id := target.FieldByName("ID")
	if id.IsValid() && id.CanSet() {
		id.SetInt(parentID)
	}
	loaded := target.FieldByName("Value")
	if loaded.IsValid() && loaded.CanSet() {
		loaded.SetZero()
	}
}

func inlineModelID(model any) int64 {
	value := reflect.ValueOf(model)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	id := value.FieldByName("ID")
	if !id.IsValid() {
		return 0
	}
	return id.Int()
}
