package forms

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/i18n"
)

func TestLocalizedValidationWithBundle(t *testing.T) {
	previous := i18n.DefaultBundle
	bundle := i18n.NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(`msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8"

msgid "This field is required."
msgstr "Este campo es obligatorio."

msgid "Ensure this value has at least %d characters."
msgstr "Asegure que este valor tenga al menos %d caracteres."

msgid "Select a valid choice."
msgstr "Seleccione una opción válida."

msgid "ManagementForm data is missing or has been tampered with."
msgstr "Faltan datos del formulario de gestión o fueron alterados."
`)); err != nil {
		t.Fatal(err)
	}
	i18n.SetDefaultBundle(bundle)
	defer i18n.SetDefaultBundle(previous)
	ctx := i18n.WithLocale(context.Background(), "es")

	required := New(Char("Name", Required()))
	required.SetContext(ctx).Bind(url.Values{})
	if required.IsValid() {
		t.Fatal("required field accepted")
	}
	if got := required.Errors()["Name"][0]; got != "Este campo es obligatorio." {
		t.Errorf("required message = %q", got)
	}

	short := New(Char("Code", MinLength(4)))
	short.SetContext(ctx).Bind(url.Values{"Code": {"abc"}})
	if short.IsValid() {
		t.Fatal("short value accepted")
	}
	if got := short.Errors()["Code"][0]; got != "Asegure que este valor tenga al menos 4 caracteres." {
		t.Errorf("length message = %q", got)
	}

	choice := New(ChoiceField("Kind", Options(Choice{Value: "a", Label: "A"})))
	choice.SetContext(ctx).Bind(url.Values{"Kind": {"b"}})
	if choice.IsValid() {
		t.Fatal("invalid choice accepted")
	}
	if got := choice.Errors()["Kind"][0]; got != "Seleccione una opción válida." {
		t.Errorf("choice message = %q", got)
	}

	formset := NewFormSet("", func() *Form { return New(Char("Name")) }, 0)
	formset.SetContext(ctx).Bind(url.Values{})
	errors := formset.ManagementErrors()
	if len(errors) == 0 || errors[0] != "Faltan datos del formulario de gestión o fueron alterados." {
		t.Fatalf("formset errors = %v", errors)
	}
}

func TestTranslateHook(t *testing.T) {
	previous := Translate
	Translate = func(_ context.Context, msgid string) string {
		if msgid == "This field is required." {
			return "custom required"
		}
		return msgid
	}
	defer func() { Translate = previous }()
	form := New(Char("Name", Required()))
	form.Bind(url.Values{})
	if form.IsValid() {
		t.Fatal("required field accepted")
	}
	if got := form.Errors()["Name"][0]; got != "custom required" {
		t.Errorf("custom translation = %q", got)
	}
}
