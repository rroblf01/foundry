package testcase

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type FactoryItem struct {
	orm.Model
	Name  string `foundry:"CharField,max_length=100"`
	Score int    `foundry:"IntegerField,default=0"`
}

func (FactoryItem) Meta() orm.Meta {
	return orm.Meta{TableName: "testcase_factory_items", AppLabel: "tests"}
}

func init() { _ = orm.TryRegister[FactoryItem]() }

func TestFactory(t *testing.T) {
	schema, err := orm.SchemaFor[FactoryItem]()
	if err != nil {
		t.Fatal(err)
	}
	environment := New(t, WithModels(schema))
	factory := NewFactory(t, func(item *FactoryItem, sequence int) {
		item.Name = fmt.Sprintf("item-%d", sequence)
		item.Score = sequence
	})
	built := factory.Build(func(item *FactoryItem) { item.Name = "built" })
	if built.ID != 0 || built.Name != "built" || built.Score != 1 {
		t.Fatalf("built = %+v", built)
	}
	created := factory.Create(environment.Ctx, func(item *FactoryItem) { item.Name = "created" })
	if created.ID == 0 || created.Name != "created" || created.Score != 2 {
		t.Fatalf("created = %+v", created)
	}
	items := factory.CreateMany(environment.Ctx, 3)
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	for i, item := range items {
		if item.ID == 0 || item.Score != i+3 {
			t.Fatalf("item %d = %+v", i, item)
		}
	}
	if err := Set(created, "Score", 99); err != nil {
		t.Fatal(err)
	}
	if created.Score != 99 {
		t.Fatalf("score = %d", created.Score)
	}
	if err := Set(created, "Missing", 1); err == nil {
		t.Fatal("unknown field accepted")
	}
	if err := Set[FactoryItem](nil, "Name", "x"); err == nil {
		t.Fatal("nil object accepted")
	}
	factory.Reset()
	if built := factory.Build(); built.Score != 1 {
		t.Fatalf("reset sequence = %d", built.Score)
	}
	count, err := orm.Objects[FactoryItem]().Count(environment.Ctx)
	if err != nil || count != 4 {
		t.Fatalf("count = %d, %v", count, err)
	}
	var nilFactory *Factory[FactoryItem]
	defer func() {
		if recover() == nil {
			t.Error("nil factory did not panic")
		}
	}()
	nilFactory.Build()
}

func TestMySQLEnvironment(t *testing.T) {
	adminDSN := strings.TrimSpace(os.Getenv("TEST_MYSQL_ADMIN_URL"))
	if adminDSN == "" {
		testenv.Skip(t, "TEST_MYSQL_ADMIN_URL", "set TEST_MYSQL_ADMIN_URL to run MySQL testcase tests")
	}
	schema, err := orm.SchemaFor[Note]()
	if err != nil {
		t.Fatal(err)
	}
	environment := New(t, WithMySQL(adminDSN), WithMySQLAdmin(adminDSN), WithModels(schema))
	if environment.MySQLDatabase == "" || !strings.HasPrefix(environment.MySQLDatabase, "foundry_test_") {
		t.Fatalf("database = %q", environment.MySQLDatabase)
	}
	checkEnvironment(t, environment)
	if _, err := orm.Objects[Note]().Delete(environment.Ctx); err != nil {
		t.Fatal(err)
	}
	factory := NewFactory(t, func(note *Note, sequence int) {
		note.Title = fmt.Sprintf("factory-%d", sequence)
	})
	created := factory.Create(environment.Ctx)
	if created.ID == 0 || created.Title != "factory-1" {
		t.Fatalf("created = %+v", created)
	}
	_ = context.Background()
}
