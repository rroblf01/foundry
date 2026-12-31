package forms

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/validators"
)

func TestNullBooleanAndErrorMessages(t *testing.T) {
	form := New(
		NullBooleanField("ok"),
		Char("name", Required(), MaxLength(3), ErrorMessages(map[string]string{"required": "Who?", "max_length": "Short (%d)."})),
		Integer("age", MinValue(18), ErrorMessages(map[string]string{"min_value": "Too young.", "invalid": "Digits."})),
	)
	form.Bind(url.Values{"ok": {"unknown"}, "age": {"x"}})
	if form.IsValid() {
		t.Fatal("valid")
	}
	if got := fmt.Sprint(form.Errors()); got != "map[age:[Digits.] name:[Who?]]" {
		t.Fatalf("errors = %s", got)
	}
	form.Bind(url.Values{"ok": {"false"}, "name": {"abcd"}, "age": {"3"}})
	form.IsValid()
	if got := fmt.Sprint(form.Errors()); got != "map[age:[Too young.] name:[Short (3).]]" {
		t.Fatalf("errors = %s", got)
	}
	if form.CleanedData()["ok"] != false {
		t.Fatalf("ok = %v", form.CleanedData()["ok"])
	}
	if html := form.AsDiv(); !strings.Contains(html, `<option value="false" selected>No</option>`) {
		t.Fatalf("html = %s", html)
	}
}

func TestSelectDateAndMultiValue(t *testing.T) {
	newForm := func() *Form {
		return New(
			Date("born", Required(), SelectDateWidget(2000, 2001), Initial(time.Date(1999, 2, 3, 0, 0, 0, 0, time.UTC))),
			MultiValueField("phone", []*Field{Char("code"), Char("number")},
				func(v []any) (any, error) { return fmt.Sprint(v[0], "-", v[1]), nil },
				Decompress(func(initial any) []any {
					code, number, _ := strings.Cut(initial.(string), "-")
					return []any{code, number}
				}), Initial("34-600")),
		)
	}
	html := newForm().AsDiv()
	for _, want := range []string{`name="born_year"`, `<option value="1999" selected>1999</option>`, `<option value="3" selected>3</option>`, `name="phone_0" value="34"`, `name="phone_1" value="600"`, `for="id_born_year"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in %s", want, html)
		}
	}
	form := newForm().Bind(url.Values{"born_year": {"2000"}, "born_month": {"2"}, "born_day": {"29"}, "phone_0": {"1"}, "phone_1": {"2"}})
	if !form.IsValid() {
		t.Fatal(form.Errors())
	}
	if date := form.CleanedData()["born"].(time.Time); date.Format("2006-01-02") != "2000-02-29" || form.CleanedData()["phone"] != "1-2" {
		t.Fatalf("cleaned = %v", form.CleanedData())
	}
	if !form.HasChanged("born") || !form.HasChanged("phone") {
		t.Error("not changed")
	}
	same := newForm().Bind(url.Values{"born_year": {"1999"}, "born_month": {"2"}, "born_day": {"3"}, "phone_0": {"34"}, "phone_1": {"600"}})
	if same.HasChanged("born") || same.HasChanged("phone") {
		t.Error("changed")
	}
	bad := newForm().Bind(url.Values{"born_year": {"2001"}, "born_month": {"2"}, "born_day": {"29"}, "phone_0": {"1"}})
	bad.IsValid()
	if got := fmt.Sprint(bad.Errors()); got != "map[born:[Enter a valid date.]]" {
		t.Errorf("errors = %s", got)
	}
}

func TestFormSetClean(t *testing.T) {
	formset := NewFormSet("x", func() *Form { return New(Char("title"), Date("on", SelectDateWidget(2000))) }, 2)
	formset.Clean(func(fs *FormSet) error {
		seen := map[any]bool{}
		for i, form := range fs.Forms() {
			if fs.Deleted(i) || fs.Empty(i) || !form.IsValid() {
				continue
			}
			title := form.CleanedData()["title"]
			if seen[title] {
				return errors.New("Titles must be distinct.")
			}
			seen[title] = true
		}
		return nil
	})
	values := url.Values{"x-TOTAL_FORMS": {"2"}, "x-INITIAL_FORMS": {"0"}, "x-0-title": {"a"}, "x-1-title": {"a"},
		"x-0-on_year": {"2000"}, "x-0-on_month": {"1"}, "x-0-on_day": {"2"}}
	formset.Bind(values)
	if formset.IsValid() || formset.IsValid() {
		t.Fatal("valid")
	}
	if got := formset.NonFormErrors(); len(got) != 1 || got[0] != "Titles must be distinct." {
		t.Fatalf("errors = %v", got)
	}
	if !strings.Contains(formset.AsDiv(), "Titles must be distinct.") {
		t.Error("error not rendered")
	}
	if on := formset.Forms()[0].CleanedData()["on"]; on == nil {
		t.Error("multi input lost in formset")
	}
	values.Set("x-1-title", "b")
	if !formset.Bind(values).IsValid() {
		t.Fatal(formset.NonFormErrors())
	}
}

type validatedAccount struct {
	orm.Model
	Code   string `foundry:"CharField,max_length=20"`
	Site   string `foundry:"URLField,blank,max_length=200"`
	Score  *int   `foundry:"IntegerField,null,blank"`
	Active *bool  `foundry:"BooleanField,null,blank"`
}

func (validatedAccount) Meta() orm.Meta {
	return orm.Meta{TableName: "validated_accounts", Validators: map[string][]orm.Validator{
		"Code": {orm.Validator(validators.Regex("^A", "Codes start with A."))},
		"Score": {func(value any) error {
			if *value.(*int) < 10 {
				return errors.New("Score is too low.")
			}
			return nil
		}},
	}}
}

func (a *validatedAccount) Validate(context.Context) error {
	if a.Code == "Abad" {
		return errs.NewFieldError("Code", "Rejected by the model.")
	}
	return nil
}

func TestModelFormRunsModelValidators(t *testing.T) {
	_ = orm.TryRegister[validatedAccount]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "v.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	defer orm.SetDatabase(connection)()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE validated_accounts (id INTEGER PRIMARY KEY, code TEXT NOT NULL, site TEXT NOT NULL, score INTEGER, active BOOLEAN)`); err != nil {
		t.Fatal(err)
	}
	form, err := NewModelForm[validatedAccount]()
	if err != nil {
		t.Fatal(err)
	}
	form.Bind(url.Values{"Code": {"B"}, "Score": {"3"}})
	if form.IsValid() {
		t.Fatal("valid")
	}
	if got := fmt.Sprint(form.Errors()); got != "map[Code:[Codes start with A.] Score:[Score is too low.]]" {
		t.Fatalf("errors = %s", got)
	}
	// The model's Validate hook needs the object, so Save reports it.
	form.Bind(url.Values{"Code": {"Abad"}})
	if !form.IsValid() {
		t.Fatal(form.Errors())
	}
	if err := form.Save(ctx, &validatedAccount{}); err == nil || form.IsValid() || len(form.Errors()["Code"]) != 1 {
		t.Fatalf("save = %v, %v", err, form.Errors())
	}
	account := &validatedAccount{}
	form.Bind(url.Values{"Code": {"A1"}, "Site": {"example.com"}, "Active": {"false"}})
	if err := form.Save(ctx, account); err != nil {
		t.Fatal(err)
	}
	if account.Site != "https://example.com" || account.Active == nil || *account.Active {
		t.Fatalf("account = %+v", account)
	}
	form.Bind(url.Values{"Code": {"A1"}, "Active": {"unknown"}})
	if err := form.Save(ctx, account); err != nil || account.Active != nil {
		t.Fatalf("unknown = %v %+v", err, account)
	}
}
