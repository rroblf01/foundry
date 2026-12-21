package api

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type apiCompositeTenant struct {
	orm.Model
	Tenant string `foundry:"CharField,max_length=30"`
	Code   string `foundry:"CharField,max_length=30"`
	Name   string `foundry:"CharField,max_length=80"`
}

func (apiCompositeTenant) Meta() orm.Meta {
	return orm.Meta{TableName: "api_cfk_tenants", PrimaryKey: []string{"Tenant", "Code"}}
}

type apiCompositeChild struct {
	orm.Model
	Ref  orm.FK[apiCompositeTenant] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name string                     `foundry:"CharField,max_length=80"`
}

func (apiCompositeChild) Meta() orm.Meta { return orm.Meta{TableName: "api_cfk_children"} }

func init() {
	_ = orm.TryRegister[apiCompositeTenant]()
	_ = orm.TryRegister[apiCompositeChild]()
}

func TestAPISerializerCompositeRelation(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "api-cfk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE api_cfk_tenants (tenant TEXT NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (tenant, code))`,
		`CREATE TABLE api_cfk_children (id INTEGER PRIMARY KEY, ref_id TEXT NOT NULL, name TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	tenant := &apiCompositeTenant{Tenant: "acme", Code: "a1", Name: "Acme One"}
	if err := orm.Create(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	serializer, err := NewSerializer[apiCompositeChild]()
	if err != nil {
		t.Fatal(err)
	}
	created, err := serializer.Save(ctx, map[string]any{
		"ref":  []any{"acme", "a1"},
		"name": "child",
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Ref.Keys) != 2 || created.Ref.Keys[1] != "a1" {
		t.Fatalf("created composite relation = %+v", created.Ref)
	}
	encoded := serializer.Serialize(created)
	ref, ok := encoded["ref"].([]any)
	if !ok || len(ref) != 2 || ref[0] != "acme" || ref[1] != "a1" {
		t.Fatalf("serialized composite ref = %#v", encoded["ref"])
	}
	loaded, err := orm.Objects[apiCompositeChild]().Get(ctx, "ID", created.ID)
	if err != nil || len(loaded.Ref.Keys) != 2 {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
	// JSON API accepts an array for the composite relation and returns the same
	// shape through the ViewSet.
	viewset := &ViewSet[apiCompositeChild]{
		Serializer: serializer,
		Queryset:   func(*web.Request) *orm.QuerySet[apiCompositeChild] { return orm.Objects[apiCompositeChild]() },
	}
	router := NewRouter("api")
	if err := router.Register("children", viewset); err != nil {
		t.Fatal(err)
	}
	recorder := apiRequest(t, router.URLs(), http.MethodPost, "/api/children/", `{"ref":["acme","a1"],"name":"http-child"}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("api create status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	decodeBody(t, recorder, &body)
	refValues, ok := body["ref"].([]any)
	if !ok || len(refValues) != 2 || refValues[0] != "acme" {
		t.Fatalf("api response ref = %#v", body["ref"])
	}
	recorder = apiRequest(t, router.URLs(), http.MethodPatch, "/api/children/"+scalarString(body["id"])+"/", `{"ref":["acme","a1"],"name":"patched"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("api patch status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}
