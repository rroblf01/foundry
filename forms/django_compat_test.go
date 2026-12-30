package forms

import (
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/templates"
)

func TestCleanHookFieldErrors(t *testing.T) {
	build := func() *Form {
		form := New(Char("password"), Char("confirm"), Char("name", Required()))
		form.CleanField("name", func(value any) (any, error) {
			if value == "admin" {
				return nil, errors.New("Reserved name.")
			}
			return strings.ToUpper(value.(string)), nil
		})
		form.Clean(func(f *Form) error {
			data := f.CleanedData()
			if data["password"] != data["confirm"] {
				validation := &errs.ValidationError{}
				validation.Add("confirm", "%s", "Passwords differ.")
				return validation
			}
			if data["name"] == "ROOT" {
				return errors.New("Not allowed.")
			}
			return nil
		})
		return form
	}
	form := build().Bind(url.Values{"password": {"a"}, "confirm": {"a"}, "name": {"bo"}})
	if !form.IsValid() || form.CleanedData()["name"] != "BO" {
		t.Fatalf("errors = %v data = %v", form.Errors(), form.CleanedData())
	}
	form = build().Bind(url.Values{"password": {"a"}, "confirm": {"b"}, "name": {"admin"}})
	if form.IsValid() {
		t.Fatal("expected errors")
	}
	want := map[string][]string{"name": {"Reserved name."}, "confirm": {"Passwords differ."}}
	if !reflect.DeepEqual(form.Errors(), want) {
		t.Fatalf("errors = %v", form.Errors())
	}
	if _, ok := form.CleanedData()["confirm"]; ok {
		t.Fatal("field with an error stayed in cleaned data")
	}
	form = build().Bind(url.Values{"name": {"root"}})
	if form.IsValid() || form.Errors()[""][0] != "Not allowed." {
		t.Fatalf("errors = %v", form.Errors())
	}
}

func TestExtraFields(t *testing.T) {
	choices := Options(Choice{"a", "A"}, Choice{"b", "B"})
	form := New(
		URL("site"), Slug("slug"), UUID("id"), Decimal("price", 5, 2), JSON("meta"),
		MultipleChoiceField("tags", choices, CheckboxSelectMultiple()),
		ChoiceField("kind", choices, RadioSelect()), Hidden("next", Initial("/x")),
		Integer("age", MinValue(18), MaxValue(99)),
	)
	form.Bind(url.Values{
		"site": {"example.com"}, "slug": {"a-b"}, "id": {"123E4567E89B12D3A456426614174000"},
		"price": {"123.45"}, "meta": {`{"a":1}`}, "tags": {"a", "b"}, "kind": {"b"}, "next": {"/y"}, "age": {"30"},
	})
	if !form.IsValid() {
		t.Fatal(form.Errors())
	}
	data := form.CleanedData()
	if data["site"] != "https://example.com" || data["id"] != "123e4567-e89b-12d3-a456-426614174000" || data["price"] != "123.45" {
		t.Errorf("data = %v", data)
	}
	if !reflect.DeepEqual(data["tags"], []string{"a", "b"}) || string(data["meta"].(json.RawMessage)) != `{"a":1}` {
		t.Errorf("data = %v", data)
	}
	html := form.AsDiv()
	for _, want := range []string{
		`<input type="checkbox" id="id_tags_1" name="tags" value="b" checked> B`,
		`<input type="radio" id="id_kind_1" name="kind" value="b" checked> B`,
		`<input type="hidden" id="id_next" name="next" value="/y">`,
		`type="number" id="id_age" name="age" value="30" max="99" min="18"`,
		`step="0.01"`, `type="url"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}
	bad := New(URL("site"), Slug("slug"), UUID("id"), Decimal("price", 4, 2), JSON("meta"),
		MultipleChoiceField("tags", choices, Required()), Integer("age", MinValue(18)))
	bad.Bind(url.Values{"site": {"http://"}, "slug": {"a b"}, "id": {"x"}, "price": {"123.4"}, "meta": {"{"}, "tags": {"z"}, "age": {"3"}})
	if bad.IsValid() || len(bad.Errors()) != 7 {
		t.Fatalf("errors = %v", bad.Errors())
	}
	if got := bad.Errors()["age"][0]; got != "Ensure this value is greater than or equal to 18." {
		t.Errorf("age error = %q", got)
	}
}

func TestPrefixAndHasChanged(t *testing.T) {
	form := New(Char("name", Initial("a")), MultipleChoiceField("tags", Options(Choice{"a", "A"}, Choice{"b", "B"}), Initial([]string{"b", "a"})))
	form.SetPrefix("p")
	form.Bind(url.Values{"p-name": {"z"}, "p-tags": {"a", "b"}})
	if !form.IsValid() || form.CleanedData()["name"] != "z" {
		t.Fatalf("data = %v %v", form.CleanedData(), form.Errors())
	}
	if !form.HasChanged("name") || form.HasChanged("tags") {
		t.Errorf("changed = %v", form.Changed())
	}
}

func TestFormInTemplates(t *testing.T) {
	form := New(Char("email", Label("<Mail>"), Required(), Help("h")), Hidden("next"))
	form.Bind(url.Values{"email": {""}})
	render := func(source string) string {
		t.Helper()
		var out strings.Builder
		if err := templates.New().RenderString(&out, "t", source, templates.D{"form": form}); err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		return out.String()
	}
	for source, want := range map[string]string{
		`{{ form }}`:      `<div class="form-row">`,
		`{{ form.as_p }}`: `<p class="form-row">`,
		`{% for field in form %}{{ field.label_tag }}{{ field }}{% for e in field.errors %}{{ e }}{% endfor %}{% endfor %}`: `<label for="id_email">&lt;Mail&gt;</label><input type="text" id="id_email"`,
		`{{ form.email.help_text }}|{{ form.email.id_for_label }}|{{ form.is_bound }}`:                                      "h|id_email|True",
		`{% for f in form.hidden_fields %}{{ f }}{% endfor %}`:                                                              `<input type="hidden" id="id_next"`,
		`{% if form.errors %}bad{% endif %} {{ form.email.errors|length }} {{ form.visible_fields|length }}`:                "bad 1 1",
		`{{ form.AsDiv|safe }}`:                     `<div class="form-row">`,
		`{{ form.email.value }}{{ form.missing }}|`: "|",
	} {
		if got := render(source); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want %q", source, got, want)
		}
	}
}
