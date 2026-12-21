package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
)

type cfkTenant struct {
	Model
	Tenant string `foundry:"CharField,max_length=40"`
	Code   string `foundry:"CharField,max_length=40"`
	Name   string `foundry:"CharField,max_length=100"`
}

func (cfkTenant) Meta() Meta {
	return Meta{TableName: "cfk_tenants", PrimaryKey: []string{"Tenant", "Code"}}
}

type cfkChild struct {
	Model
	Ref   FK[cfkTenant] `foundry:"ForeignKey,on_delete=CASCADE,related_name=children"`
	Owner FK[cfkTenant] `foundry:"OneToOne,on_delete=CASCADE"`
	Name  string        `foundry:"CharField,max_length=80"`
}

func (cfkChild) Meta() Meta { return Meta{TableName: "cfk_children", Ordering: []string{"ID"}} }

func init() {
	_ = TryRegister[cfkTenant]()
	_ = TryRegister[cfkChild]()
}

func openCompositeFKDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cfk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	restore := SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE cfk_tenants (tenant TEXT NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (tenant, code))`,
		`CREATE TABLE cfk_children (id INTEGER PRIMARY KEY, ref_id TEXT NOT NULL, owner_id TEXT NOT NULL UNIQUE, name TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompositeForeignKeyAndOneToOne(t *testing.T) {
	openCompositeFKDB(t)
	ctx := context.Background()
	acme := &cfkTenant{Tenant: "acme", Code: "a1", Name: "Acme One"}
	acme2 := &cfkTenant{Tenant: "acme", Code: "a2", Name: "Acme Two"}
	for _, item := range []*cfkTenant{acme, acme2} {
		if err := Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	// FK.Set/Get with composite target.
	var fk FK[cfkTenant]
	if err := fk.Set(acme); err != nil {
		t.Fatal(err)
	}
	if !fk.IsSet() || len(fk.Keys) != 2 {
		t.Fatalf("set composite fk = %+v", fk)
	}
	loadedFK, err := fk.Get(ctx)
	if err != nil || loadedFK.Name != "Acme One" {
		t.Fatalf("fk.Get = %+v, %v", loadedFK, err)
	}
	if err := fk.Set(nil); err != nil || fk.IsSet() {
		t.Fatalf("clear composite fk = %+v, %v", fk, err)
	}

	child := &cfkChild{Name: "first"}
	if err := child.Ref.Set(acme); err != nil {
		t.Fatal(err)
	}
	if err := child.Owner.Set(acme2); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, child); err != nil {
		t.Fatal(err)
	}
	if child.ID == 0 {
		t.Fatal("child id not assigned")
	}
	loaded, err := Objects[cfkChild]().Get(ctx, "ID", child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Ref.IsSet() || !loaded.Owner.IsSet() {
		t.Fatalf("loaded composite relations not set: %+v", loaded)
	}
	refTenant, err := loaded.Ref.Get(ctx)
	if err != nil || refTenant.Tenant != "acme" || refTenant.Code != "a1" || refTenant.Name != "Acme One" {
		t.Fatalf("loaded ref = %+v, %v", refTenant, err)
	}
	ownerTenant, err := loaded.Owner.Get(ctx)
	if err != nil || ownerTenant.Code != "a2" {
		t.Fatalf("loaded owner = %+v, %v", ownerTenant, err)
	}
	// Save preserves composite relations.
	loaded.Name = "renamed"
	if err := Save(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Objects[cfkChild]().Get(ctx, "ID", child.ID)
	if err != nil || reloaded.Name != "renamed" || len(reloaded.Ref.Keys) != 2 || reloaded.Ref.Keys[1] != "a1" {
		t.Fatalf("reloaded = %+v, %v", reloaded, err)
	}

	// Filtering by composite relation accepts a model, a key tuple, or the
	// encoded key string.
	for _, value := range []any{acme, []any{"acme", "a1"}, []string{"acme", "a1"}} {
		found, err := Objects[cfkChild]().Filter("Ref", value).All(ctx)
		if err != nil || len(found) != 1 || found[0].ID != child.ID {
			t.Fatalf("Fliter Ref=%#v -> %+v, %v", value, found, err)
		}
	}
	encoded, err := EncodeRelationKey([]any{"acme", "a2"})
	if err != nil {
		t.Fatal(err)
	}
	found, err := Objects[cfkChild]().Filter("Owner", encoded).All(ctx)
	if err != nil || len(found) != 1 {
		t.Fatalf("fliter encoded owner = %+v, %v", found, err)
	}
	// SelectRelated and PrefetchRelated load composite targets.
	related, err := Objects[cfkChild]().SelectRelated("Ref").Get(ctx, "ID", child.ID)
	if err != nil || related.Ref.Value == nil || related.Ref.Value.Code != "a1" {
		t.Fatalf("select_related composite = %+v, %v", related, err)
	}
	prefetched, err := Objects[cfkChild]().PrefetchRelated("Owner").All(ctx)
	if err != nil || len(prefetched) != 1 || prefetched[0].Owner.Value == nil || prefetched[0].Owner.Value.Code != "a2" {
		t.Fatalf("prefetch composite = %+v, %v", prefetched, err)
	}
	// Reverse relation helper.
	reverse, err := RelatedAll[cfkChild](ctx, acme, "children")
	if err != nil || len(reverse) != 1 || reverse[0].ID != child.ID {
		t.Fatalf("RelatedAll composite = %+v, %v", reverse, err)
	}
	// QuerySet.Update with a composite relation value.
	updated, err := Objects[cfkChild]().Filter("ID", child.ID).Update(ctx, "Ref", acme2)
	if err != nil || updated != 1 {
		t.Fatalf("update composite relation = %d, %v", updated, err)
	}
	reloaded, err = Objects[cfkChild]().Get(ctx, "ID", child.ID)
	if err != nil || reloaded.Ref.Keys[1] != "a2" {
		t.Fatalf("updated composite relation = %+v, %v", reloaded, err)
	}
	// Null/unset behavior.
	var missing FK[cfkTenant]
	if _, err := missing.Get(ctx); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("unset FK.Get error = %v", err)
	}
}
