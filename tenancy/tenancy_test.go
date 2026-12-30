package tenancy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type tenantDoc struct {
	orm.Model
	TenantID int64  `foundry:"IntegerField,column=tenant_id"`
	Title    string `foundry:"CharField,max_length=100"`
}

func (tenantDoc) Meta() orm.Meta { return orm.Meta{TableName: "tenant_docs"} }

func init() { _ = orm.TryRegister[tenantDoc]() }

func TestContextHelpers(t *testing.T) {
	ctx := context.Background()
	if ID(ctx) != 0 || Slug(ctx) != "" {
		t.Fatal("empty context has a tenant")
	}
	if _, err := Require(ctx); err == nil {
		t.Fatal("empty context satisfied Require")
	}
	tenant := &Tenant{ID: 7, Slug: "acme", Name: "Acme"}
	ctx = WithTenant(ctx, tenant)
	got, ok := FromContext(ctx)
	if !ok || got != tenant || ID(ctx) != 7 || Slug(ctx) != "acme" {
		t.Fatalf("tenant = %+v", got)
	}
	if _, err := Require(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := FromContext(WithTenant(ctx, nil)); ok {
		t.Fatal("nil tenant accepted")
	}
}

func TestResolverAndMiddleware(t *testing.T) {
	tenants := map[string]*Tenant{"acme": {ID: 1, Slug: "acme"}, "globex": {ID: 2, Slug: "globex"}}
	lookup := func(_ context.Context, slug string) (*Tenant, error) { return tenants[slug], nil }
	resolver := HeaderResolver("X-Tenant", lookup)
	handler := Middleware(MiddlewareOptions{Resolver: resolver, Required: true})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenant, ok := FromContext(r.Context())
		if !ok {
			t.Fatal("tenant missing in handler")
		}
		_, _ = w.Write([]byte(tenant.Slug))
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("X-Tenant", "globex")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Body.String() != "globex" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/", nil))
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing status = %d", missing.Code)
	}

	subdomain := SubdomainResolver("example.com", lookup)
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	request.Host = "acme.example.com:8080"
	tenant, err := subdomain(request)
	if err != nil || tenant == nil || tenant.Slug != "acme" {
		t.Fatalf("subdomain = %+v, %v", tenant, err)
	}
	request.Host = "example.com"
	if tenant, _ := subdomain(request); tenant != nil {
		t.Fatal("root domain resolved a tenant")
	}
}

func TestScope(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "tenancy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE tenant_docs (id INTEGER PRIMARY KEY, tenant_id INTEGER NOT NULL, title TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*tenantDoc{
		{TenantID: 1, Title: "one"}, {TenantID: 2, Title: "two"}, {TenantID: 1, Title: "three"},
	} {
		if err := orm.Create(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
	items, err := Scope(WithTenant(ctx, &Tenant{ID: 1}), orm.Objects[tenantDoc](), "TenantID").All(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("scoped = %+v, %v", items, err)
	}
	items, err = Scope(ctx, orm.Objects[tenantDoc](), "TenantID").All(ctx)
	if err != nil || len(items) != 3 {
		t.Fatalf("unscoped = %+v, %v", items, err)
	}
	items, err = ScopeStrict(ctx, orm.Objects[tenantDoc](), "TenantID").All(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("strict without tenant = %+v, %v", items, err)
	}
	items, err = ScopeStrict(WithTenant(ctx, &Tenant{ID: 2}), orm.Objects[tenantDoc](), "TenantID").All(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("strict = %+v, %v", items, err)
	}
	if Scope[*tenantDoc](ctx, nil, "TenantID") != nil {
		t.Fatal("nil queryset not preserved")
	}
}

func TestMiddlewareHidesResolverErrors(t *testing.T) {
	resolver := Resolver(func(*http.Request) (*Tenant, error) {
		return nil, errors.New("pq: password authentication failed")
	})
	handler := Middleware(MiddlewareOptions{Resolver: resolver})(http.NotFoundHandler())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "password") {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
}
