package testcase_test

import (
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

type parityLine struct {
	orm.Model
	ID    int64  `foundry:"BigAutoField,primary_key"`
	Price int    `foundry:"IntegerField"`
	Qty   int    `foundry:"IntegerField"`
	Total int    `foundry:"IntegerField,generated=price * qty"`
	Tag   string `foundry:"CharField,max_length=40,generated=coalesce(note, 'none')"`
	Note  string `foundry:"CharField,max_length=40,blank"`
}

func TestParityGeneratedFields(t *testing.T) {
	orm.Register[parityLine]()
	schema, err := orm.SchemaFor[parityLine]()
	must(t, err)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		line := &parityLine{Price: 3, Qty: 4, Note: "n", Total: 999}
		must(t, orm.Create(ctx, line))
		if line.Total != 12 || line.Tag != "n" {
			t.Fatalf("after create: %d %q", line.Total, line.Tag)
		}
		line.Qty = 5
		must(t, orm.Save(ctx, line))
		if line.Total != 15 {
			t.Errorf("after save: %d", line.Total)
		}
		batch := []parityLine{{Price: 2, Qty: 2}, {Price: 1, Qty: 7}}
		must(t, orm.BulkCreate(ctx, batch))
		if batch[0].Total != 4 || batch[1].Total != 7 {
			t.Errorf("after bulk create: %d %d", batch[0].Total, batch[1].Total)
		}
		for _, item := range batch {
			stored, err := orm.Objects[parityLine]().Filter("ID", item.ID).Get(ctx)
			must(t, err)
			if stored.Price != item.Price || stored.Qty != item.Qty {
				t.Errorf("bulk create gave the wrong id: %+v is %+v", item, stored)
			}
		}
		_, err := orm.Objects[parityLine]().Filter("ID", line.ID).Update(ctx, "Price", 10)
		must(t, err)
		found, err := orm.Objects[parityLine]().Filter("Total", 50).Get(ctx)
		must(t, err)
		if found.ID != line.ID {
			t.Errorf("filter on a generated column: %+v", found)
		}
		if _, err := orm.Objects[parityLine]().Update(ctx, "Total", 1); err == nil || !strings.Contains(err.Error(), "generated") {
			t.Errorf("writing a generated column: %v", err)
		}
	}, testcase.WithModels(schema))
}

func TestGeneratedFieldMigrations(t *testing.T) {
	orm.Register[parityLine]()
	schema, err := orm.SchemaFor[parityLine]()
	must(t, err)
	state := migrations.NewState()
	first := &migrations.Migration{App: "gen", Name: "0001", Operations: migrations.Detect([]orm.SchemaModel{schema}, state)}
	must(t, state.Apply(first.Operations))
	if pending := migrations.Detect([]orm.SchemaModel{schema}, state); len(pending) != 0 {
		t.Fatalf("unchanged model: %v", pending)
	}
	changed := schema
	changed.Fields = append([]orm.SchemaField(nil), schema.Fields...)
	for i := range changed.Fields {
		if changed.Fields[i].Name == "Total" {
			changed.Fields[i].Generated = "price + qty"
		}
	}
	second := &migrations.Migration{App: "gen", Name: "0002", Dependencies: []migrations.Dependency{{App: "gen", Name: "0001"}},
		Operations: migrations.Detect([]orm.SchemaModel{changed}, state)}
	if len(second.Operations) != 2 {
		t.Fatalf("changed expression: %v", second.Operations)
	}
	// The generated migrations run on every database and keep the rows.
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		_, err := migrations.Apply(env.Ctx, env.DB, []*migrations.Migration{first})
		must(t, err)
		line := &parityLine{Price: 3, Qty: 4}
		must(t, orm.Create(env.Ctx, line))
		_, err = migrations.Apply(env.Ctx, env.DB, []*migrations.Migration{first, second})
		must(t, err)
		must(t, line.RefreshFromDB(env.Ctx))
		if line.Total != 7 {
			t.Errorf("after changing the expression: %d", line.Total)
		}
	}, testcase.WithoutSchema())
}
