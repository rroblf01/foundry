package forms

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
)

type disabledItem struct {
	orm.Model
	Title  string `foundry:"CharField,max_length=100"`
	Count  int    `foundry:"IntegerField"`
	Active bool   `foundry:"BooleanField"`
}

func (disabledItem) Meta() orm.Meta { return orm.Meta{TableName: "disabled_items"} }

func init() { _ = orm.TryRegister[disabledItem]() }

func TestDisabledFieldSemantics(t *testing.T) {
	form := New(
		Char("Name", Required(), Initial("Original"), Disabled()),
		Integer("Count", Required(), Initial(7), Disabled()),
		Boolean("Active", Initial(true), Disabled()),
		Char("Empty", Required(), Disabled()),
	)
	form.Bind(url.Values{
		"Name":   {"Hacked"},
		"Count":  {"not a number"},
		"Active": {"off"},
		"Empty":  {"submitted"},
	})
	if !form.IsValid() {
		t.Fatalf("disabled form invalid: %v", form.Errors())
	}
	cleaned := form.CleanedData()
	if cleaned["Name"] != "Original" {
		t.Errorf("Name = %#v", cleaned["Name"])
	}
	if cleaned["Count"] != int64(7) {
		t.Errorf("Count = %#v", cleaned["Count"])
	}
	if cleaned["Active"] != true {
		t.Errorf("Active = %#v", cleaned["Active"])
	}
	if cleaned["Empty"] != "" {
		t.Errorf("Empty = %#v", cleaned["Empty"])
	}
	if form.Value("Name") != "Original" || form.Value("Empty") != "" {
		t.Errorf("Value = %q / %q", form.Value("Name"), form.Value("Empty"))
	}
	if values := form.Values("Name"); len(values) != 1 || values[0] != "Original" {
		t.Errorf("Values = %v", values)
	}
	if form.HasChanged("Name") || form.HasChanged("Empty") {
		t.Error("disabled field reported as changed")
	}
	html := form.AsDiv()
	for _, want := range []string{`value="Original"`, `value="7"`, ` disabled`} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered form missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "Hacked") || strings.Contains(html, "submitted") {
		t.Errorf("submitted disabled value rendered:\n%s", html)
	}
}

func TestDisabledModelFormUsesInitialAndSaves(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "disabled.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE disabled_items (
		id INTEGER PRIMARY KEY, title TEXT NOT NULL, count INTEGER NOT NULL, active INTEGER NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}

	form, err := NewModelForm[disabledItem]()
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range form.Fields() {
		field.Disabled = true
		switch field.Name {
		case "Title":
			field.Initial = "Original"
		case "Count":
			field.Initial = 7
		case "Active":
			field.Initial = true
		}
	}
	form.Bind(url.Values{
		"Title":  {"Hacked"},
		"Count":  {"999"},
		"Active": {"off"},
	})
	if !form.IsValid() {
		t.Fatalf("model form invalid: %v", form.Errors())
	}
	item := disabledItem{}
	if err := form.Save(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if item.Title != "Original" || item.Count != 7 || !item.Active {
		t.Fatalf("saved disabled values = %+v", item)
	}
	reloaded, err := orm.Objects[disabledItem]().Get(ctx, "ID", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Title != "Original" || reloaded.Count != 7 || !reloaded.Active {
		t.Fatalf("reloaded disabled values = %+v", reloaded)
	}
}
