package forms

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestCleanHooks(t *testing.T) {
	build := func(data url.Values) *Form {
		form := New(Char("name", Required()), Char("password"), Char("confirm"))
		form.CleanField("name", func(value any) (any, error) {
			name := strings.ToUpper(value.(string))
			if name == "ADMIN" {
				return nil, errors.New("reserved")
			}
			return name, nil
		})
		form.Clean(func(f *Form) error {
			if f.CleanedData()["password"] != f.CleanedData()["confirm"] {
				f.AddFieldError("confirm", "mismatch")
				return errors.New("check the passwords")
			}
			return nil
		})
		return form.Bind(data)
	}
	valid := build(url.Values{"name": {"ana"}, "password": {"x"}, "confirm": {"x"}})
	if !valid.IsValid() || valid.CleanedData()["name"] != "ANA" {
		t.Fatalf("errors = %v, data = %v", valid.Errors(), valid.CleanedData())
	}
	invalid := build(url.Values{"name": {"admin"}, "password": {"x"}, "confirm": {"y"}})
	if invalid.IsValid() {
		t.Fatal("invalid form accepted")
	}
	got := invalid.Errors()
	if len(got["name"]) != 1 || len(got["confirm"]) != 1 || len(got[""]) != 1 {
		t.Fatalf("errors = %v", got)
	}
	if _, ok := invalid.CleanedData()["confirm"]; ok {
		t.Fatal("field with an error left in CleanedData")
	}
}

func TestModelFieldFormats(t *testing.T) {
	for _, tc := range []struct {
		kind, input string
		valid       bool
	}{
		{"SlugField", "a-b_1", true},
		{"SlugField", "a b", false},
		{"URLField", "https://example.com/x", true},
		{"URLField", "javascript:alert(1)", false},
		{"UUIDField", "123e4567-e89b-12d3-a456-426614174000", true},
		{"UUIDField", "nope", false},
		{"PositiveIntegerField", "3", true},
		{"PositiveIntegerField", "-3", false},
	} {
		field := formFieldFor(orm.SchemaField{Name: "f", Type: tc.kind, Editable: true})
		form := New(field).Bind(url.Values{"f": {tc.input}})
		if got := form.IsValid(); got != tc.valid {
			t.Errorf("%s %q: valid = %v (%v)", tc.kind, tc.input, got, form.Errors())
		}
	}
}
