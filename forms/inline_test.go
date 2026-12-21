package forms

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type inlineParent struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (inlineParent) Meta() orm.Meta { return orm.Meta{TableName: "inline_parents"} }

type inlineChild struct {
	orm.Model
	Parent orm.FK[inlineParent] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name   string               `foundry:"CharField,max_length=100"`
}

func (inlineChild) Meta() orm.Meta { return orm.Meta{TableName: "inline_children"} }

type inlineGrandchild struct {
	orm.Model
	Child orm.FK[inlineChild] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name  string              `foundry:"CharField,max_length=100"`
}

func (inlineGrandchild) Meta() orm.Meta { return orm.Meta{TableName: "inline_grandchildren"} }

func init() {
	_ = orm.TryRegister[inlineParent]()
	_ = orm.TryRegister[inlineChild]()
	_ = orm.TryRegister[inlineGrandchild]()
}

func runNestedInline(t *testing.T, connection db.DB) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	pg := strings.EqualFold(connection.Dialect().Name(), "postgres")
	id := "INTEGER PRIMARY KEY"
	fk := "INTEGER"
	if pg {
		id = "BIGSERIAL PRIMARY KEY"
		fk = "BIGINT"
	}
	for _, table := range []string{"inline_grandchildren", "inline_children", "inline_parents"} {
		_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	}
	t.Cleanup(func() {
		for _, table := range []string{"inline_grandchildren", "inline_children", "inline_parents"} {
			_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+table)
		}
	})
	for _, statement := range []string{
		"CREATE TABLE inline_parents (id " + id + ", name TEXT NOT NULL)",
		"CREATE TABLE inline_children (id " + id + ", parent_id " + fk + " NOT NULL, name TEXT NOT NULL)",
		"CREATE TABLE inline_grandchildren (id " + id + ", child_id " + fk + " NOT NULL, name TEXT NOT NULL)",
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	parent := &inlineParent{Name: "Parent"}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	children, err := NewInlineFormSet[inlineChild]("Parent", "children", 1)
	if err != nil {
		t.Fatal(err)
	}
	grandchildren, err := NewInlineFormSet[inlineGrandchild]("Child", "children-0-grandchildren", 1)
	if err != nil {
		t.Fatal(err)
	}
	children.AddNested(0, grandchildren)
	values := url.Values{
		"children-TOTAL_FORMS":                   {"1"},
		"children-INITIAL_FORMS":                 {"0"},
		"children-MIN_NUM_FORMS":                 {"0"},
		"children-MAX_NUM_FORMS":                 {"1000"},
		"children-0-Name":                        {"Child"},
		"children-0-grandchildren-TOTAL_FORMS":   {"1"},
		"children-0-grandchildren-INITIAL_FORMS": {"0"},
		"children-0-grandchildren-0-Name":        {"Grandchild"},
	}
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := children.BindRequest(request); err != nil {
		t.Fatal(err)
	}
	if !children.IsValid() {
		t.Fatalf("errors = %v", children.ErrorMessages())
	}
	if err := children.SaveForParent(ctx, parent.ID); err != nil {
		t.Fatalf("save: %v", err)
	}
	child, err := orm.Objects[inlineChild]().Filter("Parent", parent.ID).First(ctx)
	if err != nil || child.Name != "Child" {
		t.Fatalf("child = %+v, %v", child, err)
	}
	grandchild, err := orm.Objects[inlineGrandchild]().Filter("Child", child.ID).First(ctx)
	if err != nil || grandchild.Name != "Grandchild" {
		t.Fatalf("grandchild = %+v, %v", grandchild, err)
	}
	html := children.AsDiv()
	if !strings.Contains(html, `name="children-0-Name"`) || !strings.Contains(html, `name="children-0-grandchildren-0-Name"`) {
		t.Fatalf("nested HTML = %s", html)
	}

	// Existing rows load their IDs and values, then update in place.
	edit, err := NewInlineFormSet[inlineChild]("Parent", "children", 1)
	if err != nil {
		t.Fatal(err)
	}
	editNested, err := NewInlineFormSet[inlineGrandchild]("Child", "children-0-grandchildren", 1)
	if err != nil {
		t.Fatal(err)
	}
	edit.AddNested(0, editNested)
	if err := edit.LoadInitial(ctx, parent.ID); err != nil {
		t.Fatalf("load initial: %v", err)
	}
	initialHTML := edit.AsDiv()
	if !strings.Contains(initialHTML, `name="children-0-id"`) ||
		!strings.Contains(initialHTML, `name="children-0-grandchildren-0-id"`) ||
		!strings.Contains(initialHTML, "Child") || !strings.Contains(initialHTML, "Grandchild") {
		t.Fatalf("initial inline HTML = %s", initialHTML)
	}
	editValues := url.Values{
		"children-TOTAL_FORMS":                   {"1"},
		"children-INITIAL_FORMS":                 {"1"},
		"children-0-id":                          {fmt.Sprint(child.ID)},
		"children-0-Name":                        {"Child updated"},
		"children-0-grandchildren-TOTAL_FORMS":   {"1"},
		"children-0-grandchildren-INITIAL_FORMS": {"1"},
		"children-0-grandchildren-0-id":          {fmt.Sprint(grandchild.ID)},
		"children-0-grandchildren-0-Name":        {"Grandchild updated"},
	}
	editRequest := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(editValues.Encode()))
	editRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := edit.BindRequest(editRequest); err != nil {
		t.Fatal(err)
	}
	if !edit.IsValid() {
		t.Fatalf("edit errors = %v", edit.ErrorMessages())
	}
	if err := edit.SaveForParent(ctx, parent.ID); err != nil {
		t.Fatalf("edit save: %v", err)
	}
	updatedChild, err := orm.Objects[inlineChild]().Filter("Parent", parent.ID).First(ctx)
	if err != nil || updatedChild.ID != child.ID || updatedChild.Name != "Child updated" {
		t.Fatalf("updated child = %+v, %v", updatedChild, err)
	}
	updatedGrandchild, err := orm.Objects[inlineGrandchild]().Filter("Child", updatedChild.ID).First(ctx)
	if err != nil || updatedGrandchild.ID != grandchild.ID || updatedGrandchild.Name != "Grandchild updated" {
		t.Fatalf("updated grandchild = %+v, %v", updatedGrandchild, err)
	}
	if count, err := orm.Objects[inlineChild]().Filter("Parent", parent.ID).Count(ctx); err != nil || count != 1 {
		t.Fatalf("duplicate children = %d, %v", count, err)
	}
}

func TestNestedInlineFormSetSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "inline.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runNestedInline(t, connection)
}

func TestNestedInlineFormSetPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL inline tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	runNestedInline(t, pool)
}
