package saas

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestTenantScopedProjects(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "saas.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE saas_tenants (id INTEGER PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE saas_projects (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, name TEXT NOT NULL, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	acme := &Tenant{Name: "Acme", Slug: "acme"}
	globex := &Tenant{Name: "Globex", Slug: "globex"}
	for _, tenant := range []*Tenant{acme, globex} {
		if err := orm.Create(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		tenant *Tenant
		name   string
	}{{acme, "Acme site"}, {globex, "Globex site"}} {
		project := &Project{Name: item.name}
		if err := project.Tenant.Set(item.tenant); err != nil {
			t.Fatal(err)
		}
		if err := orm.Create(ctx, project); err != nil {
			t.Fatal(err)
		}
	}
	items, err := scopedProjects(WithTenant(ctx, "acme"), orm.Objects[Project]()).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "Acme site" {
		t.Fatalf("tenant projects = %+v", items)
	}
	if got := TenantFrom(WithTenant(context.Background(), "ACME")); got != "acme" {
		t.Fatalf("tenant = %q", got)
	}
}
