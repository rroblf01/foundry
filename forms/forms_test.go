package forms

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
)

func TestFieldValidation(t *testing.T) {
	cases := []struct {
		name    string
		field   *Field
		raw     []string
		want    any
		wantErr bool
	}{
		{"required", Char("name", Required()), nil, nil, true},
		{"trimmed", Char("name"), []string{"  hello  "}, "hello", false},
		{"maxlength", Char("name", MaxLength(3)), []string{"abcd"}, nil, true},
		{"minlength", Char("name", MinLength(3)), []string{"ab"}, nil, true},
		{"email ok", Email("email"), []string{"a@b.co"}, "a@b.co", false},
		{"email bad", Email("email"), []string{"nope"}, nil, true},
		{"integer", Integer("age"), []string{"42"}, int64(42), false},
		{"integer bad", Integer("age"), []string{"x"}, nil, true},
		{"float", Float("score"), []string{"1.5"}, 1.5, false},
		{"boolean on", Boolean("active"), []string{"on"}, true, false},
		{"boolean off", Boolean("active"), nil, false, false},
		{"boolean required", Boolean("active", Required()), nil, nil, true},
		{"date", Date("day"), []string{"2026-12-10"}, nil, false},
		{"date bad", Date("day"), []string{"10/12"}, nil, true},
		{"choice", ChoiceField("plan", Options(Choice{Value: "pro"})), []string{"pro"}, "pro", false},
		{"choice bad", ChoiceField("plan", Options(Choice{Value: "pro"})), []string{"free"}, nil, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			value, message := tt.field.clean(tt.raw)
			if tt.wantErr {
				if message == "" {
					t.Fatalf("expected an error, got %v", value)
				}
				return
			}
			if message != "" {
				t.Fatalf("unexpected error %q", message)
			}
			if tt.want != nil && value != tt.want {
				t.Errorf("value = %#v, want %#v", value, tt.want)
			}
		})
	}
}

func TestFormValidation(t *testing.T) {
	form := New(
		Char("name", Required(), MaxLength(10)),
		Email("email", Required()),
		Integer("age"),
		Boolean("active"),
	)
	form.Bind(url.Values{
		"name":   {"Alice"},
		"email":  {"alice@example.com"},
		"age":    {"30"},
		"active": {"on"},
	})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	cleaned := form.CleanedData()
	if cleaned["name"] != "Alice" || cleaned["email"] != "alice@example.com" ||
		cleaned["age"] != int64(30) || cleaned["active"] != true {
		t.Fatalf("cleaned = %v", cleaned)
	}

	invalid := New(Char("name", Required()), Email("email", Required()), Integer("age"))
	invalid.Bind(url.Values{"name": {""}, "email": {"bad"}, "age": {"nope"}})
	if invalid.IsValid() {
		t.Fatal("invalid form reported valid")
	}
	errorsByField := invalid.Errors()
	for _, field := range []string{"name", "email", "age"} {
		if len(errorsByField[field]) == 0 {
			t.Errorf("missing error for %s", field)
		}
	}
	invalid.AddError("form is broken")
	if len(invalid.Errors()[""]) != 1 {
		t.Errorf("non-field errors = %v", invalid.Errors()[""])
	}

	empty := New(Integer("age"))
	empty.Bind(url.Values{})
	if !empty.IsValid() || empty.CleanedData()["age"] != nil {
		t.Errorf("optional integer = %v", empty.CleanedData())
	}
}

func TestFormRendering(t *testing.T) {
	form := New(
		Char("name", Required(), Label("Your name")),
		Text("bio"),
		Boolean("active", Initial("on")),
		ChoiceField("plan", Options(Choice{Value: "pro", Label: "Pro"})),
	)
	form.Bind(url.Values{"name": {`<Alice>`}, "bio": {"line1"}, "plan": {"pro"}})
	form.IsValid()
	html := form.AsDiv()
	for _, want := range []string{
		`<label for="id_name">Your name</label>`,
		`value="&lt;Alice&gt;"`,
		`<textarea id="id_bio" name="bio"`,
		`type="checkbox"`,
		`<option value="pro" selected>Pro</option>`,
		`name="csrfmiddlewaretoken"`, // not rendered by forms; placeholder
	} {
		if want == `name="csrfmiddlewaretoken"` {
			if strings.Contains(html, want) {
				t.Error("form rendered a CSRF token")
			}
			continue
		}
		if !strings.Contains(html, want) {
			t.Errorf("html missing %q:\n%s", want, html)
		}
	}

	invalid := New(Char("name", Required()))
	invalid.Bind(url.Values{})
	invalid.IsValid()
	if !strings.Contains(invalid.AsDiv(), "This field is required.") {
		t.Errorf("error not rendered: %s", invalid.AsDiv())
	}
}

type regUser struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Age    *int   `foundry:"IntegerField,null"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (regUser) Meta() orm.Meta { return orm.Meta{TableName: "reg_users"} }

func TestModelForm(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "forms.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx,
		`CREATE TABLE reg_users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[regUser](); err != nil {
		t.Fatal(err)
	}

	form, err := NewModelForm[regUser]()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(form.Fields()))
	for i, field := range form.Fields() {
		names[i] = field.Name
	}
	want := []string{"Name", "Age", "Active"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("fields = %v, want %v", names, want)
	}

	form.Bind(url.Values{"Name": {"Alice"}, "Age": {"30"}, "Active": {"on"}})
	user := regUser{}
	if err := form.Save(ctx, &user); err != nil {
		t.Fatalf("save: %v", err)
	}
	if user.ID == 0 || user.Name != "Alice" || user.Age == nil || *user.Age != 30 || !user.Active {
		t.Fatalf("user = %+v", user)
	}
	count, err := orm.Objects[regUser]().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}

	missing := regUser{}
	invalid, err := NewModelForm[regUser]()
	if err != nil {
		t.Fatal(err)
	}
	invalid.Bind(url.Values{})
	err = invalid.Save(ctx, &missing)
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if missing.Name != "" {
		t.Error("invalid save modified the model")
	}

	only, err := NewModelForm[regUser]("Name")
	if err != nil {
		t.Fatal(err)
	}
	if len(only.Fields()) != 1 || only.Fields()[0].Name != "Name" {
		t.Errorf("include = %v", only.Fields())
	}
}

type uniqueFormItem struct {
	orm.Model
	Code string `foundry:"CharField,max_length=40,unique"`
}

func (uniqueFormItem) Meta() orm.Meta { return orm.Meta{TableName: "unique_form_items"} }

func TestModelFormUniqueIntegrityBecomesValidationError(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unique-forms.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE unique_form_items (id INTEGER PRIMARY KEY, code TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[uniqueFormItem](); err != nil {
		t.Fatal(err)
	}
	first, err := NewModelForm[uniqueFormItem]()
	if err != nil {
		t.Fatal(err)
	}
	first.Bind(url.Values{"Code": {"same"}})
	var firstItem uniqueFormItem
	if err := first.Save(ctx, &firstItem); err != nil {
		t.Fatalf("first save: %v", err)
	}
	second, err := NewModelForm[uniqueFormItem]()
	if err != nil {
		t.Fatal(err)
	}
	second.Bind(url.Values{"Code": {"same"}})
	var secondItem uniqueFormItem
	err = second.Save(ctx, &secondItem)
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("duplicate save error = %v, want ValidationError", err)
	}
	if len(second.Errors()[""]) == 0 {
		t.Fatalf("duplicate save did not attach a non-field error: %v", second.Errors())
	}
	count, countErr := orm.Objects[uniqueFormItem]().Count(ctx)
	if countErr != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, countErr)
	}
}

func TestFormSetIgnoresEmptyExtraForms(t *testing.T) {
	formset := NewFormSet("items", func() *Form { return New(Char("Name", Required())) }, 0)
	formset.SetInitialForms(0)
	formset.Bind(url.Values{
		"items-TOTAL_FORMS":   {"2"},
		"items-INITIAL_FORMS": {"0"},
		"items-MAX_NUM_FORMS": {"1000"},
		"items-0-Name":        {"One"},
		"items-1-Name":        {""},
	})
	if !formset.IsValid() {
		t.Fatalf("empty extra form was not ignored: %v", formset.ErrorMessages())
	}
	if formset.Empty(0) || !formset.Empty(1) {
		t.Fatalf("empty flags = %v, %v", formset.Empty(0), formset.Empty(1))
	}
}

func TestUnboundFormHasNoErrors(t *testing.T) {
	form := New(Char("name", Required()))
	if errors := form.Errors(); len(errors) != 0 {
		t.Fatalf("unbound errors = %v", errors)
	}
	form.Bind(url.Values{})
	if errors := form.Errors(); len(errors["name"]) == 0 {
		t.Fatal("bound empty form did not report a required error")
	}
}

func TestFieldAttrsAndChanged(t *testing.T) {
	name := Char("name", Label("Name"), Initial("Alice"), Attrs(map[string]string{
		"class": "wide", "placeholder": "Your name", "id": "ignored",
	}))
	active := Boolean("active", Label("Active"), Initial(true))
	form := New(name, active)
	html := form.AsDiv()
	if !strings.Contains(html, `class="wide"`) || !strings.Contains(html, `placeholder="Your name"`) {
		t.Fatalf("attrs missing:\n%s", html)
	}
	if strings.Contains(html, `id="ignored"`) {
		t.Error("reserved id attribute was overridden")
	}
	if form.HasChanged("name") {
		t.Error("unbound form reports a change")
	}
	form.Bind(url.Values{"name": {"Alice"}, "active": {"on"}})
	if form.HasChanged("name") || form.HasChanged("active") {
		t.Fatalf("unchanged form reports %v", form.Changed())
	}
	form.Bind(url.Values{"name": {"Bob"}})
	if !form.HasChanged("name") || !form.HasChanged("active") {
		t.Fatalf("changes = %v", form.Changed())
	}
	if _, ok := form.Changed()["active"]; !ok {
		t.Fatal("unchecked boolean was not reported")
	}
}

func TestDurationAndIPFields(t *testing.T) {
	form := New(Duration("duration", Required()), IP("ip", Required()))
	form.Bind(url.Values{"duration": {"1h30m"}, "ip": {"2001:db8::1"}})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	if got := form.CleanedData()["duration"]; got != 90*time.Minute {
		t.Fatalf("duration = %v", got)
	}
	if got := form.CleanedData()["ip"]; got != "2001:db8::1" {
		t.Fatalf("ip = %v", got)
	}
	form.Bind(url.Values{"duration": {"soon"}, "ip": {"999.1.1.1"}})
	errors := form.Errors()
	if len(errors["duration"]) == 0 || len(errors["ip"]) == 0 {
		t.Fatalf("errors = %v", errors)
	}
}

func TestFieldMediaAndValidators(t *testing.T) {
	reject := func(value any) error {
		if value == "bad" {
			return errors.New("bad value")
		}
		return nil
	}
	form := New(
		Char("name", WithMedia([]string{"/a.css", "/shared.css"}, []string{"/a.js"}), Validators(reject)),
		Char("other", WithMedia([]string{"/shared.css"}, []string{"/b.js"})),
	)
	media := form.Media()
	if len(media.CSS) != 2 || len(media.JS) != 2 {
		t.Fatalf("media = %+v", media)
	}
	rendered := media.Render()
	if !strings.Contains(rendered, `href="/a.css"`) || !strings.Contains(rendered, `<script src="/a.js"></script>`) {
		t.Fatalf("media render = %q", rendered)
	}
	form.Bind(url.Values{"name": {"ok"}, "other": {"x"}})
	if !form.IsValid() {
		t.Fatalf("valid errors = %v", form.Errors())
	}
	form.Bind(url.Values{"name": {"bad"}, "other": {"x"}})
	if messages := form.Errors()["name"]; len(messages) != 1 || messages[0] != "bad value" {
		t.Fatalf("validator errors = %v", messages)
	}
}

type choiceUser struct {
	orm.Model
	Status string `foundry:"CharField,max_length=20,choices=draft:Draft|published:Published,verbose_name=State,help_text=Choose a state"`
	Hidden string `foundry:"CharField,max_length=10,editable=false"`
}

func (choiceUser) Meta() orm.Meta { return orm.Meta{TableName: "choice_users"} }

func TestModelFormChoicesAndMetadata(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "choices.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE choice_users (id INTEGER PRIMARY KEY, status TEXT NOT NULL, hidden TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[choiceUser](); err != nil {
		t.Fatal(err)
	}
	form, err := NewModelForm[choiceUser]()
	if err != nil {
		t.Fatal(err)
	}
	fields := form.Fields()
	if len(fields) != 1 || fields[0].Name != "Status" || fields[0].Label != "State" || fields[0].Help == "" {
		t.Fatalf("fields = %+v", fields)
	}
	if len(fields[0].Choices) != 2 || fields[0].Choices[1].Label != "Published" {
		t.Fatalf("choices = %+v", fields[0].Choices)
	}
	if !strings.Contains(form.AsDiv(), `<option value="published">Published</option>`) {
		t.Fatalf("rendered = %s", form.AsDiv())
	}
	form.Bind(url.Values{"Status": {"invalid"}})
	if form.IsValid() || len(form.Errors()["Status"]) == 0 {
		t.Fatalf("invalid choice accepted: %v", form.Errors())
	}
	form.Bind(url.Values{"Status": {"published"}})
	user := choiceUser{}
	if err := form.Save(ctx, &user); err != nil {
		t.Fatal(err)
	}
	if user.Status != "published" || user.Hidden != "" {
		t.Fatalf("user = %+v", user)
	}
}

func TestTimeField(t *testing.T) {
	field := Time("At", Required(), Initial(time.Date(0, 1, 1, 14, 30, 0, 0, time.UTC)))
	form := New(field)
	html := form.AsDiv()
	if !strings.Contains(html, `type="time"`) || !strings.Contains(html, `step="1"`) ||
		!strings.Contains(html, `value="14:30:00"`) {
		t.Fatalf("time HTML = %q", html)
	}
	form.Bind(url.Values{"At": {"14:45"}})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	value, ok := form.CleanedData()["At"].(time.Time)
	if !ok || value.Hour() != 14 || value.Minute() != 45 {
		t.Fatalf("cleaned = %#v", form.CleanedData()["At"])
	}

	invalid := New(Time("At", Required()))
	invalid.Bind(url.Values{"At": {"25:99"}})
	if invalid.IsValid() {
		t.Fatal("invalid time accepted")
	}
	if got := invalid.Errors()["At"]; len(got) == 0 || !strings.Contains(got[0], "valid time") {
		t.Fatalf("errors = %v", invalid.Errors())
	}
}

func TestTimeFieldModelFormMapping(t *testing.T) {
	field := formFieldFor(orm.SchemaField{Name: "At", Type: "TimeField", Editable: true})
	if field == nil || field.Type != TypeTime {
		t.Fatalf("field = %#v", field)
	}
}

func TestSplitDateTimeField(t *testing.T) {
	initial := time.Date(2026, 12, 14, 9, 30, 5, 0, time.UTC)
	field := SplitDateTime("At", Required(), Initial(initial))
	form := New(field)
	html := form.AsDiv()
	for _, want := range []string{`name="At_date"`, `name="At_time"`, `value="2026-12-14"`, `value="09:30:05"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("split HTML missing %q:\n%s", want, html)
		}
	}
	form.Bind(url.Values{
		"At_date": {"2026-12-15"},
		"At_time": {"14:45:30"},
	})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	value, ok := form.CleanedData()["At"].(time.Time)
	if !ok || value.Year() != 2026 || value.Month() != time.December || value.Day() != 15 ||
		value.Hour() != 14 || value.Minute() != 45 || value.Second() != 30 {
		t.Fatalf("cleaned = %#v", form.CleanedData()["At"])
	}

	partial := New(SplitDateTime("At", Required()))
	partial.Bind(url.Values{"At_date": {"2026-12-15"}})
	if partial.IsValid() {
		t.Fatal("partial split datetime accepted")
	}
	if got := partial.Errors()["At"]; len(got) == 0 || !strings.Contains(got[0], "date and time") {
		t.Fatalf("errors = %v", partial.Errors())
	}
}

func TestFormRenderVariantsAndBoundFields(t *testing.T) {
	form := New(
		Char("name", Required(), Label("Name"), Help("Your full name")),
		Boolean("active", Initial(true)),
	)
	form.Bind(url.Values{"name": {"<Alice>"}, "active": {"on"}})
	form.IsValid()
	form.AddFieldError("name", "This field is required.")
	form.AddError("General <problem>")
	bound := form.BoundFields()
	if len(bound) != 2 {
		t.Fatalf("bound fields = %d", len(bound))
	}
	name := bound[0]
	if name.Name != "name" || name.HTMLName != "name" || name.ID != "id_name" ||
		name.IDForLabel != "id_name" || name.Label != "Name" || name.Help != "Your full name" ||
		!name.Required || !name.HasErrors || len(name.Errors) != 1 || name.Value != "<Alice>" {
		t.Fatalf("bound field = %+v", name)
	}
	if !strings.Contains(name.Widget, `value="&lt;Alice&gt;"`) || !strings.Contains(name.LabelTag, `<label for="id_name">Name</label>`) {
		t.Fatalf("bound markup = %+v", name)
	}
	for variant, html := range map[string]string{
		"p": form.AsP(), "ul": form.AsUl(), "table": form.AsTable(),
	} {
		for _, want := range []string{"&lt;Alice&gt;", "Name", "Your full name", "This field is required.", "General &lt;problem&gt;"} {
			if !strings.Contains(html, want) {
				t.Errorf("As%s missing %q:\n%s", strings.ToUpper(variant), want, html)
			}
		}
		if strings.Contains(html, "General <problem>") {
			t.Errorf("As%s did not escape non-field error: %s", variant, html)
		}
	}
	if strings.Contains(form.AsP(), `<script>`) || !strings.HasPrefix(form.AsP(), `<ul class="errorlist nonfield">`) {
		t.Fatalf("AsP markup = %s", form.AsP())
	}
	if strings.HasPrefix(form.AsUl(), `<ul`) || !strings.Contains(form.AsUl(), `<li class="errorlist nonfield">`) {
		t.Fatalf("AsUl markup = %s", form.AsUl())
	}
	if row, ok := form.FieldP("name"); !ok || !strings.Contains(row, "Your full name") {
		t.Fatalf("FieldP = %q, %v", row, ok)
	}
	if row, ok := form.FieldUl("name"); !ok || !strings.HasPrefix(row, `<li class="form-row">`) {
		t.Fatalf("FieldUl = %q, %v", row, ok)
	}
	if row, ok := form.FieldTable("name"); !ok || !strings.HasPrefix(row, `<tr class="form-row"><th>`) {
		t.Fatalf("FieldTable = %q, %v", row, ok)
	}
	if _, ok := form.FieldP("missing"); ok {
		t.Fatal("missing field rendered")
	}
	if !strings.Contains(DefaultCSS, ".form-row") || !strings.Contains(DefaultCSS, ".errorlist") {
		t.Fatal("DefaultCSS is incomplete")
	}
}

func TestFormBoundFieldsInTemplate(t *testing.T) {
	engine := templates.New()
	if _, err := engine.Parse("form.html", `{% for field in form.BoundFields %}[{{ field.Name }}:{{ field.Label }}:{{ field.Widget|safe }}]{% endfor %}`); err != nil {
		t.Fatal(err)
	}
	form := New(Char("name", Label("Your name")))
	form.Bind(url.Values{"name": {"Alice"}})
	form.IsValid()
	var out strings.Builder
	if err := engine.Render(&out, "form.html", templates.D{"form": form}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `[name:Your name:<input type="text" id="id_name" name="name" value="Alice">]`) {
		t.Fatalf("template output = %q", out.String())
	}
}
