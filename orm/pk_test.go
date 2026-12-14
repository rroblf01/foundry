package orm

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
)

type pkStringItem struct {
	Model
	Slug string `foundry:"SlugField,primary_key,max_length=50"`
	Name string `foundry:"CharField,max_length=100"`
}

func (pkStringItem) Meta() Meta { return Meta{TableName: "pk_string_items"} }

type pkAutoItem struct {
	Model
	Code int64  `foundry:"BigAutoField,primary_key"`
	Name string `foundry:"CharField,max_length=100"`
}

func (pkAutoItem) Meta() Meta { return Meta{TableName: "pk_auto_items"} }

type pkCompositeItem struct {
	Model
	Tenant string `foundry:"CharField,max_length=20"`
	Code   string `foundry:"CharField,max_length=20"`
	Name   string `foundry:"CharField,max_length=100"`
}

func (pkCompositeItem) Meta() Meta {
	return Meta{TableName: "pk_composite_items", PrimaryKey: []string{"Tenant", "Code"}}
}

type pkSlugParent struct {
	Model
	Slug string `foundry:"SlugField,primary_key,max_length=50"`
	Name string `foundry:"CharField,max_length=100"`
}

func (pkSlugParent) Meta() Meta { return Meta{TableName: "pk_slug_parents"} }

type pkSlugChild struct {
	Model
	Parent FK[pkSlugParent] `foundry:"ForeignKey,on_delete=CASCADE"`
	Label  string           `foundry:"CharField,max_length=100"`
}

func (pkSlugChild) Meta() Meta { return Meta{TableName: "pk_slug_children"} }

type pkMetaAndTag struct {
	Model
	A string `foundry:"CharField,max_length=20,primary_key"`
	B string `foundry:"CharField,max_length=20"`
}

func (pkMetaAndTag) Meta() Meta { return Meta{PrimaryKey: []string{"B"}} }

func init() {
	Register[pkStringItem]()
	Register[pkAutoItem]()
	Register[pkCompositeItem]()
	Register[pkSlugParent]()
	Register[pkSlugChild]()
}

func openPKDatabase(t *testing.T, statements ...string) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "pk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	restore := SetDatabase(connection)
	t.Cleanup(restore)
	for _, statement := range statements {
		if _, err := connection.Exec(context.Background(), statement); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	return connection
}

func TestCustomStringPrimaryKey(t *testing.T) {
	openPKDatabase(t, `CREATE TABLE pk_string_items (slug TEXT PRIMARY KEY, name TEXT NOT NULL)`)
	ctx := context.Background()

	meta, err := metaFor[pkStringItem]()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.PK) != 1 || meta.PK[0].GoName != "Slug" || meta.PK[0].Auto {
		t.Fatalf("primary key = %+v", meta.PK)
	}
	if meta.FieldFor("ID") != nil {
		t.Fatal("embedded Model.ID must not be a column when a custom primary key exists")
	}

	item := pkStringItem{Slug: "alpha", Name: "first"}
	if err := Create(ctx, &item); err != nil {
		t.Fatalf("create: %v", err)
	}
	item.Name = "second"
	if err := Save(ctx, &item); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := Objects[pkStringItem]().Get(ctx, "Slug", "alpha")
	if err != nil || loaded.Name != "second" {
		t.Fatalf("get = %+v, %v", loaded, err)
	}
	duplicate := pkStringItem{Slug: "alpha", Name: "duplicate"}
	if err := Create(ctx, &duplicate); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate primary key error = %v", err)
	}
	if err := Delete(ctx, &item); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if item.Slug != "" {
		t.Fatalf("primary key not cleared: %q", item.Slug)
	}
	count, err := Objects[pkStringItem]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
}

func TestCustomAutoPrimaryKey(t *testing.T) {
	openPKDatabase(t, `CREATE TABLE pk_auto_items (code INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	ctx := context.Background()

	first := pkAutoItem{Name: "first"}
	if err := Create(ctx, &first); err != nil {
		t.Fatalf("create: %v", err)
	}
	second := pkAutoItem{Name: "second"}
	if err := Create(ctx, &second); err != nil {
		t.Fatalf("create: %v", err)
	}
	if first.Code == 0 || second.Code == 0 || first.Code == second.Code {
		t.Fatalf("generated codes = %d, %d", first.Code, second.Code)
	}
	loaded, err := Objects[pkAutoItem]().Get(ctx, "Code", first.Code)
	if err != nil || loaded.Name != "first" {
		t.Fatalf("get = %+v, %v", loaded, err)
	}
}

func TestCompositePrimaryKey(t *testing.T) {
	openPKDatabase(t, `CREATE TABLE pk_composite_items (tenant TEXT NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (tenant, code))`)
	ctx := context.Background()

	meta, err := metaFor[pkCompositeItem]()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.PK) != 2 {
		t.Fatalf("primary key = %+v", meta.PK)
	}
	item := pkCompositeItem{Tenant: "acme", Code: "a1", Name: "first"}
	if err := Create(ctx, &item); err != nil {
		t.Fatalf("create: %v", err)
	}
	item.Name = "second"
	if err := Save(ctx, &item); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := item.RefreshFromDB(ctx); err != nil || item.Name != "second" {
		t.Fatalf("refresh = %+v, %v", item, err)
	}
	duplicate := pkCompositeItem{Tenant: "acme", Code: "a1", Name: "duplicate"}
	if err := Create(ctx, &duplicate); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate composite primary key error = %v", err)
	}
	other := pkCompositeItem{Tenant: "acme", Code: "a2", Name: "other"}
	if err := Create(ctx, &other); err != nil {
		t.Fatalf("create other: %v", err)
	}
	if err := Delete(ctx, &item); err != nil {
		t.Fatalf("delete: %v", err)
	}
	count, err := Objects[pkCompositeItem]().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
}

func TestForeignKeyToStringPrimaryKey(t *testing.T) {
	openPKDatabase(t,
		`CREATE TABLE pk_slug_parents (slug TEXT PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE pk_slug_children (parent_id TEXT REFERENCES pk_slug_parents (slug) ON DELETE CASCADE, label TEXT NOT NULL)`,
	)
	ctx := context.Background()

	parent := pkSlugParent{Slug: "parent", Name: "Parent"}
	if err := Create(ctx, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	child := pkSlugChild{Label: "child"}
	if err := child.Parent.Set(&parent); err != nil {
		t.Fatalf("set fk: %v", err)
	}
	if child.Parent.ID != 0 || child.Parent.Key != "parent" {
		t.Fatalf("fk = %+v", child.Parent)
	}
	if err := Create(ctx, &child); err != nil {
		t.Fatalf("create child: %v", err)
	}
	missing := pkSlugChild{Label: "missing"}
	missing.Parent.Key = "absent"
	if err := Create(ctx, &missing); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("missing parent error = %v", err)
	}
	loaded, err := Objects[pkSlugChild]().Get(ctx, "Label", "child")
	if err != nil || loaded.Parent.Key != "parent" {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
	if err := Delete(ctx, &parent); err != nil {
		t.Fatalf("delete parent: %v", err)
	}
	count, err := Objects[pkSlugChild]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("children after cascade = %d, %v", count, err)
	}
}

func TestPrimaryKeyDefinitionErrors(t *testing.T) {
	type nullPK struct {
		Model
		Slug *string `foundry:"CharField,max_length=20,primary_key"`
	}
	type duplicatePK struct {
		Model
		A string `foundry:"CharField,max_length=20,primary_key"`
		B string `foundry:"CharField,max_length=20,primary_key"`
	}
	type relationPK struct {
		Model
		Parent FK[pkSlugParent] `foundry:"ForeignKey,on_delete=CASCADE,primary_key"`
	}
	cases := []any{nullPK{}, duplicatePK{}, pkMetaAndTag{}, relationPK{}}
	for _, model := range cases {
		if _, err := buildMeta(reflect.TypeOf(model)); err == nil {
			t.Errorf("%T: buildMeta succeeded, want error", model)
		}
	}
}

func TestInBulkByStringKeys(t *testing.T) {
	openPKDatabase(t, `CREATE TABLE pk_string_items (slug TEXT PRIMARY KEY, name TEXT NOT NULL)`)
	ctx := context.Background()
	for _, item := range []pkStringItem{{Slug: "a", Name: "Alpha"}, {Slug: "b", Name: "Beta"}, {Slug: "c", Name: "Gamma"}} {
		item := item
		if err := Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := InBulkBy[pkStringItem](ctx, []string{"a", "c", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 || loaded["a"] == nil || loaded["a"].Name != "Alpha" ||
		loaded["c"] == nil || loaded["c"].Name != "Gamma" {
		t.Fatalf("loaded = %#v", loaded)
	}
	if _, ok := loaded["missing"]; ok {
		t.Fatal("missing key returned a row")
	}
}

func TestInBulkByIntKeys(t *testing.T) {
	openPKDatabase(t, `CREATE TABLE pk_auto_items (code INTEGER PRIMARY KEY, name TEXT NOT NULL)`)
	ctx := context.Background()
	for _, name := range []string{"one", "two", "three"} {
		item := pkAutoItem{Name: name}
		if err := Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := InBulkBy[pkAutoItem](ctx, []int{1, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 || loaded[1] == nil || loaded[1].Name != "one" ||
		loaded[3] == nil || loaded[3].Name != "three" {
		t.Fatalf("loaded = %#v", loaded)
	}
}

func TestInBulkByCompositeRejected(t *testing.T) {
	openPKDatabase(t)
	if _, err := InBulkBy[pkCompositeItem](context.Background(), []string{"a"}); err == nil {
		t.Fatal("composite primary key should be rejected")
	}
}
