package admin

import (
	"context"
	"testing"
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
