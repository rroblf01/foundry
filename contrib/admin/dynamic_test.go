package admin

import (
	"context"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestDynamicFieldsAndFieldsets(t *testing.T) {
	site := NewSite("Dynamic")
	if err := RegisterOn[adminOptionItem](site, Options{
		ListDisplay: []string{"Name"},
		GetFields: func(_ context.Context, object any) []string {
			if object == nil {
				return []string{"Name"}
			}
			return []string{"Name", "Note"}
		},
		GetFieldsets: func(_ context.Context, object any) []Fieldset {
			label := "Add"
			if object != nil {
				label = "Change"
			}
			return []Fieldset{{Name: label, Fields: []Field{{Name: "Name"}}}}
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminoptionitem")
	if !ok {
		t.Fatal("model not registered")
	}
	addForm, err := admin.formFor(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if names := fieldNames(addForm); len(names) != 1 || names[0] != "Name" {
		t.Fatalf("add fields = %v", names)
	}
	changeForm, err := admin.formFor(context.Background(), &adminOptionItem{})
	if err != nil {
		t.Fatal(err)
	}
	if names := fieldNames(changeForm); len(names) != 2 || names[1] != "Note" {
		t.Fatalf("change fields = %v", names)
	}
	if fieldsets := admin.fieldsetsFor(context.Background(), nil); len(fieldsets) != 1 || fieldsets[0].Name != "Add" {
		t.Fatalf("add fieldsets = %+v", fieldsets)
	}
	if fieldsets := admin.fieldsetsFor(context.Background(), &adminOptionItem{}); len(fieldsets) != 1 || fieldsets[0].Name != "Change" {
		t.Fatalf("change fieldsets = %+v", fieldsets)
	}
}

func TestDynamicFormHook(t *testing.T) {
	site := NewSite("Dynamic form")
	if err := RegisterOn[adminOptionItem](site, Options{
		ListDisplay: []string{"Name"},
		GetForm: func(context.Context, any) (Form, error) {
			return NewForm[adminOptionItem]("Name")
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "adminoptionitem")
	form, err := admin.formFor(context.Background(), &adminOptionItem{})
	if err != nil {
		t.Fatal(err)
	}
	if names := fieldNames(form); len(names) != 1 || names[0] != "Name" {
		t.Fatalf("custom form fields = %v", names)
	}
}

func TestDynamicInlineHooks(t *testing.T) {
	site := NewSite("Dynamic inlines")
	site.BasePath = "/dyn/"
	if err := RegisterOn[editableItem](site, Options{
		ListDisplay: []string{"Name"},
		GetInlineInstances: func(context.Context, any) []Inline {
			return []Inline{EditableInlineFor[editableNote]("Item", "Body")}
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "editableitem")
	inlines := admin.inlineInstances(context.Background(), &editableItem{})
	if len(inlines) != 1 || !inlines[0].editable || inlines[0].BasePath != "/dyn/" {
		t.Fatalf("inlines = %+v", inlines)
	}

	alias := NewSite("Alias")
	if err := RegisterOn[editableItem](alias, Options{
		ListDisplay: []string{"Name"},
		GetFormsets: func(context.Context, any) []Inline {
			return []Inline{InlineFor[editableNote]("Item", "Body")}
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ = alias.Lookup("admin", "editableitem")
	if inlines := admin.inlineInstances(context.Background(), nil); len(inlines) != 1 {
		t.Fatalf("GetFormsets inlines = %+v", inlines)
	}
}

func fieldNames(form Form) []string {
	fields := form.Fields()
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}
	return names
}

func TestFormfieldHooks(t *testing.T) {
	site := NewSite("Formfields")
	if err := RegisterOn[adminFilterItem](site, Options{
		ListDisplay: []string{"Name", "Status"},
		FormfieldForDbField: func(_ context.Context, _ any, field orm.SchemaField, formField *forms.Field) {
			if field.Name == "Name" {
				if formField.Attrs == nil {
					formField.Attrs = map[string]string{}
				}
				formField.Attrs["class"] = "hooked"
			}
		},
		FormfieldForChoiceField: func(_ context.Context, _ any, field orm.SchemaField, formField *forms.Field) {
			if field.Name == "Status" {
				formField.Label = "State"
			}
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "adminfilteritem")
	form, err := admin.formFor(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	name := findField(form, "Name")
	if name == nil || name.Attrs["class"] != "hooked" {
		t.Fatalf("db formfield hook = %+v", name)
	}
	status := findField(form, "Status")
	if status == nil || status.Label != "State" {
		t.Fatalf("choice formfield hook = %+v", status)
	}

	m2mSite := NewSite("Formfields m2m")
	if err := RegisterOn[adminPost](m2mSite, Options{
		ListDisplay: []string{"Title"},
		FormfieldForManyToMany: func(_ context.Context, _ any, _ orm.SchemaField, formField *forms.Field) {
			formField.Label = "Tags selected"
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ = m2mSite.Lookup("admin", "adminpost")
	form, err = admin.formFor(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tags := findField(form, "Tags")
	if tags == nil || tags.Label != "Tags selected" {
		t.Fatalf("m2m formfield hook = %+v", tags)
	}
}

func findField(form Form, name string) *forms.Field {
	for _, field := range form.Fields() {
		if field.Name == name {
			return field
		}
	}
	return nil
}

func TestLoggingHooks(t *testing.T) {
	site := NewSite("Logging")
	var events []string
	if err := RegisterOn[adminOptionItem](site, Options{
		ListDisplay: []string{"Name"},
		LogAddition: func(_ context.Context, _ *auth.User, id int64, repr string) error {
			events = append(events, "add:"+repr)
			return nil
		},
		LogChange: func(_ context.Context, _ *auth.User, id int64, repr, message string) error {
			events = append(events, "change:"+message)
			return nil
		},
		LogDeletion: func(_ context.Context, _ *auth.User, id int64, repr string) error {
			events = append(events, "delete:"+repr)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "adminoptionitem")
	user := &auth.User{}
	if err := admin.logAddition(context.Background(), user, 1, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := admin.logChange(context.Background(), user, 1, "Alpha", "updated"); err != nil {
		t.Fatal(err)
	}
	if err := admin.logDeletion(context.Background(), user, 1, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0] != "add:Alpha" || events[1] != "change:updated" || events[2] != "delete:Alpha" {
		t.Fatalf("events = %v", events)
	}
}
