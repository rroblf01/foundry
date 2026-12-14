package orm

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/db/sqlite"
)

type auditFields struct {
	Created time.Time `foundry:"DateTimeField"`
	Note    string    `foundry:"CharField,max_length=20,blank"`
}

type inheritedModel struct {
	Model
	auditFields
	Name string `foundry:"CharField,max_length=100"`
}

func (inheritedModel) Meta() Meta { return Meta{TableName: "inherited_models"} }

type proxyBase struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (proxyBase) Meta() Meta { return Meta{TableName: "proxy_bases"} }

type proxyChild proxyBase

func (proxyChild) Meta() Meta { return Meta{TableName: "ignored", ProxyOf: "proxyBase"} }

func TestAbstractFieldEmbedding(t *testing.T) {
	if err := TryRegister[inheritedModel](); err != nil {
		t.Fatal(err)
	}
	schema, err := SchemaFor[inheritedModel]()
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]string)
	for _, field := range schema.Fields {
		names[field.Name] = field.Column
	}
	if names["Created"] != "created" || names["Note"] != "note" || names["Name"] != "name" {
		t.Fatalf("fields = %+v", schema.Fields)
	}

	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "inheritance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE inherited_models (
		id INTEGER PRIMARY KEY, created TEXT NOT NULL, note TEXT NOT NULL, name TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)
	model := &inheritedModel{auditFields: auditFields{Created: stamp, Note: "note"}, Name: "abstract"}
	if err := Create(ctx, model); err != nil {
		t.Fatal(err)
	}
	loaded, err := Objects[inheritedModel]().Get(ctx, "ID", model.ID)
	if err != nil || loaded.Name != "abstract" || loaded.Note != "note" || !loaded.Created.Equal(stamp) {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
}

func TestProxyModelSharesTable(t *testing.T) {
	if err := TryRegister[proxyBase](); err != nil {
		t.Fatal(err)
	}
	if err := TryRegister[proxyChild](); err != nil {
		t.Fatal(err)
	}
	baseSchema, err := SchemaFor[proxyBase]()
	if err != nil {
		t.Fatal(err)
	}
	proxySchema, err := SchemaFor[proxyChild]()
	if err != nil {
		t.Fatal(err)
	}
	if proxySchema.Table != baseSchema.Table || !proxySchema.Unmanaged {
		t.Fatalf("proxy schema = %+v", proxySchema)
	}

	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "proxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE proxy_bases (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	child := &proxyChild{Name: "through proxy"}
	if err := Create(ctx, child); err != nil {
		t.Fatal(err)
	}
	base, err := Objects[proxyBase]().Get(ctx, "ID", child.ID)
	if err != nil || base.Name != "through proxy" {
		t.Fatalf("base = %+v, %v", base, err)
	}
}
