package admin

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type adminTimeItem struct {
	orm.Model
	At time.Time `foundry:"TimeField"`
}

func init() { _ = orm.TryRegister[adminTimeItem]() }

func TestAdminTimeFieldSupport(t *testing.T) {
	schema, err := orm.SchemaFor[adminTimeItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/timeitem"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "At"},
			ListEditable: []string{"At"},
		},
	})
	defer DefaultSite.remove(key)

	var field orm.SchemaField
	for _, candidate := range schema.Fields {
		if candidate.Name == "At" {
			field = candidate
		}
	}
	if field.Type != "TimeField" {
		t.Fatalf("field = %#v", field)
	}
	value := time.Date(0, 1, 1, 9, 5, 7, 0, time.UTC)
	if got := listInputValue(field, value); got != "09:05:07" {
		t.Fatalf("listInputValue = %q", got)
	}
	input := listEditableInput(7, "At", field, "09:05:07")
	if !strings.Contains(input, `type="time"`) || !strings.Contains(input, `step="1"`) {
		t.Fatalf("input = %q", input)
	}
	admin, ok := DefaultSite.lookupKey(key)
	if !ok {
		t.Fatal("registration missing")
	}
	if got := admin.displayFieldValue("At", value); got != "09:05:07" {
		t.Fatalf("displayFieldValue = %q", got)
	}
	results := runAdminChecks(context.Background(), nil)
	for _, result := range results {
		if result.ID == "admin.E329" {
			t.Fatalf("E329 should not be emitted: %v", results)
		}
	}
}

func TestAdminTimeFieldListEditableSave(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "timefield.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	schema, err := orm.SchemaFor[adminTimeItem]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE `+schema.Table+` (id INTEGER PRIMARY KEY, at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	site := NewSite("time-site")
	if err := RegisterOn[adminTimeItem](site, Options{
		ListDisplay:  []string{"ID", "At"},
		ListEditable: []string{"At"},
	}); err != nil {
		t.Fatal(err)
	}
	registered := site.Registered()
	if len(registered) != 1 {
		t.Fatalf("registered = %v", registered)
	}
	admin := registered[0]
	item := adminTimeItem{At: time.Date(0, 1, 1, 8, 0, 0, 0, time.UTC)}
	if err := orm.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	form, err := admin.newListForm()
	if err != nil {
		t.Fatal(err)
	}
	form.Bind(url.Values{"At": {"10:11:12"}})
	if !form.IsValid() {
		t.Fatalf("form errors = %v", form.Errors())
	}
	object, err := admin.get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := form.SaveExisting(ctx, object); err != nil {
		t.Fatal(err)
	}
	updated, err := admin.get(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	stamp := updated.(*adminTimeItem).At
	if stamp.Hour() != 10 || stamp.Minute() != 11 || stamp.Second() != 12 {
		t.Fatalf("saved time = %v", stamp)
	}
}

type adminSplitItem struct {
	orm.Model
	At time.Time `foundry:"DateTimeField"`
}

func init() { _ = orm.TryRegister[adminSplitItem]() }

func TestAdminSplitDateTimeForm(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "splitdatetime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	schema, err := orm.SchemaFor[adminSplitItem]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE `+schema.Table+` (id INTEGER PRIMARY KEY, at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	site := NewSite("split-site")
	if err := RegisterOn[adminSplitItem](site, Options{
		ListDisplay:         []string{"ID", "At"},
		SplitDateTimeFields: []string{"At"},
	}); err != nil {
		t.Fatal(err)
	}
	admin := site.Registered()[0]
	form, err := admin.newForm()
	if err != nil {
		t.Fatal(err)
	}
	var split bool
	for _, field := range form.Fields() {
		if field.Name == "At" {
			split = field.SplitDateTime
		}
	}
	if !split {
		t.Fatal("admin form did not enable SplitDateTime")
	}
	if !strings.Contains(form.AsDiv(), `name="At_date"`) {
		t.Fatalf("form HTML: %s", form.AsDiv())
	}
	form.Bind(url.Values{
		"At_date": {"2026-12-14"},
		"At_time": {"11:22:33"},
	})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	object, err := form.SaveNew(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stamp := object.(*adminSplitItem).At
	if stamp.Year() != 2026 || stamp.Hour() != 11 || stamp.Minute() != 22 || stamp.Second() != 33 {
		t.Fatalf("saved = %v", stamp)
	}
}

func TestAdminSplitDateTimeValidation(t *testing.T) {
	site := NewSite("split-invalid")
	if err := RegisterOn[adminSplitItem](site, Options{
		ListDisplay:         []string{"ID", "At"},
		SplitDateTimeFields: []string{"Missing"},
	}); err == nil {
		t.Fatal("unknown SplitDateTimeFields entry was accepted")
	}
}
