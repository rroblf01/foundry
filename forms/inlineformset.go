package forms

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strconv"

	"github.com/rroblf01/foundry/v2/errs"
	"github.com/rroblf01/foundry/v2/orm"
)

// NestedFormSet is a formset that can be attached to an inline form. It is
// bound and rendered by the parent InlineFormSet.
type NestedFormSet interface {
	BindRequest(*http.Request) error
	IsValid() bool
	LoadInitial(ctx context.Context, parentID int64) error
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

	initialIDs  []int64
	lastRequest *http.Request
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
	return &InlineFormSet[T]{
		ModelFormSet: models, ParentField: parentField,
		initialIDs: make([]int64, count),
	}, nil
}

// AddNested attaches a nested formset to the inline form at index.
func (fs *InlineFormSet[T]) AddNested(index int, nested NestedFormSet) {
	fs.nested = append(fs.nested, nestedFormSet{index: index, set: nested})
}

// BindRequest binds the inline and every nested formset.
func (fs *InlineFormSet[T]) BindRequest(r *http.Request) error {
	fs.lastRequest = r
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

// LoadInitial populates existing children and their nested forms. The count
// passed to NewInlineFormSet is treated as the number of blank extra rows.
func (fs *InlineFormSet[T]) LoadInitial(ctx context.Context, parentID int64) error {
	if fs.ParentField == "" {
		return errs.ImproperlyConfigured("forms: inline formset has no parent field")
	}
	objects, err := orm.Objects[T]().Filter(fs.ParentField, parentID).OrderBy("ID").All(ctx)
	if err != nil {
		return err
	}
	for len(fs.Forms()) < len(objects) {
		fs.AddForm()
	}
	if len(fs.initialIDs) < len(fs.Forms()) {
		fs.initialIDs = append(fs.initialIDs, make([]int64, len(fs.Forms())-len(fs.initialIDs))...)
	}
	for index := range objects {
		if index >= len(fs.ModelForms()) {
			break
		}
		object := &objects[index]
		form := fs.ModelForms()[index]
		if err := form.SetInitialModel(ctx, object); err != nil {
			return err
		}
		id := inlineModelID(object)
		fs.initialIDs[index] = id
		for _, nested := range fs.nested {
			if nested.index == index {
				if err := nested.set.LoadInitial(ctx, id); err != nil {
					return err
				}
			}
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
	existing, err := fs.loadExisting(ctx, parentID)
	if err != nil {
		return err
	}
	fs.Prepare = func(model *T) {
		setInlineForeignKey(model, fs.ParentField, parentID)
	}
	if _, err := fs.ModelFormSet.SaveWithObjects(ctx, existing); err != nil {
		return err
	}
	for index, object := range existing {
		if object != nil && fs.Deleted(index) {
			if err := orm.Delete(ctx, object); err != nil {
				return err
			}
		}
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
		id := ""
		if index < len(fs.initialIDs) && fs.initialIDs[index] != 0 {
			id = fmt.Sprint(fs.initialIDs[index])
		}
		if fs.lastRequest != nil {
			if submitted := fs.lastRequest.PostFormValue(fs.formPrefix(index) + "-id"); submitted != "" {
				id = submitted
			}
		}
		if id != "" {
			out += `<input type="hidden" name="` + fs.formPrefix(index) + `-id" value="` + id + `">`
		}
		for _, nested := range fs.nested {
			if nested.index == index {
				out += nested.set.AsDiv()
			}
		}
		return out
	})
}

func (fs *InlineFormSet[T]) loadExisting(ctx context.Context, parentID int64) ([]*T, error) {
	total := fs.TotalForms()
	existing := make([]*T, total)
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	pkName := ""
	for _, field := range schema.Fields {
		if field.PrimaryKey {
			pkName = field.Name
			break
		}
	}
	for index := 0; index < total; index++ {
		raw := ""
		if fs.lastRequest != nil {
			raw = fs.lastRequest.PostFormValue(fs.formPrefix(index) + "-id")
		}
		if raw == "" && index < len(fs.initialIDs) && fs.initialIDs[index] != 0 {
			raw = fmt.Sprint(fs.initialIDs[index])
		}
		if raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, errs.ImproperlyConfigured("forms: invalid inline primary key %q", raw)
		}
		object, err := orm.Objects[T]().Filter(pkName, id).Filter(fs.ParentField, parentID).First(ctx)
		if err != nil {
			return nil, err
		}
		existing[index] = object
	}
	return existing, nil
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
