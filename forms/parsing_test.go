package forms

import (
	"net/url"
	"strings"
	"testing"
)

func TestValueParsing(t *testing.T) {
	form := New(Boolean("b"), DateTime("d"), Float("f"), Email("e")).Bind(url.Values{
		"b": {"True"}, "d": {"2024-01-02T03:04:05"}, "f": {"NaN"}, "e": {"a@@b..c"},
	})
	if form.IsValid() {
		t.Fatal("NaN and a@@b..c must be rejected")
	}
	errors := form.Errors()
	if len(errors["f"]) == 0 || len(errors["e"]) == 0 || len(errors["d"]) != 0 || len(errors["b"]) != 0 {
		t.Fatalf("errors = %v", errors)
	}
	for _, address := range []string{"a@example.com", "a.b+c@sub.example.org", "ñ@dominio.es"} {
		if !emailPattern(address) {
			t.Errorf("%q should be valid", address)
		}
	}
}

func TestRequiredAttribute(t *testing.T) {
	form := New(Char("a", Required()), Char("b"))
	if got := form.AsP(); strings.Count(got, `required="required"`) != 1 {
		t.Fatalf("AsP = %s", got)
	}
	formset := NewFormSet("x", func() *Form { return New(Char("a", Required())) }, 1)
	for _, member := range formset.Forms() {
		if strings.Contains(member.AsP(), "required=") {
			t.Fatal("formset rows must not be required in the browser")
		}
	}
}
