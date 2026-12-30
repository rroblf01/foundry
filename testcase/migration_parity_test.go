package testcase_test

import (
	"bytes"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

type flushNode struct {
	orm.Model
	Name   string            `foundry:"CharField,max_length=20"`
	Parent orm.FK[flushNode] `foundry:"ForeignKey,null,blank,on_delete=PROTECT"`
}

func TestParityFlushSelfReference(t *testing.T) {
	orm.Register[flushNode]()
	s, _ := orm.SchemaFor[flushNode]()
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		a := &flushNode{Name: "a"}
		must(t, orm.Create(ctx, a))
		b := &flushNode{Name: "b"}
		must(t, b.Parent.Set(a))
		must(t, orm.Create(ctx, b))
		c := &flushNode{Name: "c"}
		must(t, c.Parent.Set(b))
		must(t, orm.Create(ctx, c))
		must(t, a.Parent.Set(c))
		must(t, orm.Save(ctx, a))
		restore := orm.SetDatabase(env.DB)
		defer restore()
		var out, errOut bytes.Buffer
		if code := cli.Main(ctx, &cli.Env{Settings: &conf.Settings{}, Out: &out, Err: &errOut}, []string{"flush", "--no-input"}); code != 0 {
			t.Errorf("flush: %d %s %s", code, out.String(), errOut.String())
		}
		n, err := orm.Objects[flushNode]().Count(ctx)
		if n != 0 {
			t.Errorf("rows left %d %v", n, err)
		}
	}, testcase.WithModels(s))
}

func TestParityRevertSquashedMigration(t *testing.T) {
	id := orm.SchemaField{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true}
	col := orm.SchemaField{Name: "A", Column: "a", Type: "IntegerField", SQLType: "integer", Null: true}
	first := &migrations.Migration{App: "sq", Name: "0001", Operations: migrations.Detect([]orm.SchemaModel{{Name: "Z", Table: "sq_z", Fields: []orm.SchemaField{id}}}, migrations.NewState())}
	second := &migrations.Migration{App: "sq", Name: "0002", Dependencies: []migrations.Dependency{{App: "sq", Name: "0001"}},
		Operations: []migrations.Operation{migrations.AddField{Model: "Z", Field: migrations.FieldFromSchema(col)}}}
	squash := &migrations.Migration{App: "sq", Name: "0001_squashed", Replaces: []string{"sq.0001", "sq.0002"},
		Operations: append(append([]migrations.Operation(nil), first.Operations...), second.Operations...)}
	all := []*migrations.Migration{squash}
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		has := func() bool {
			rows, err := env.DB.Query(ctx, "SELECT a FROM sq_z")
			if err != nil {
				return false
			}
			rows.Close()
			return true
		}
		// The originals were applied before the squashed migration replaced them.
		_, err := migrations.Apply(ctx, env.DB, []*migrations.Migration{first, second})
		must(t, err)
		for range 2 {
			_, reverted, err := migrations.MigrateTo(ctx, env.DB, all, "sq", migrations.Zero, migrations.ApplyOptions{})
			must(t, err)
			if len(reverted) != 1 || has() {
				t.Fatalf("reverted = %v, table exists = %v", reverted, has())
			}
			_, err = migrations.Apply(ctx, env.DB, all)
			must(t, err)
			if !has() {
				t.Fatal("table missing after re-applying a reverted squash")
			}
		}
	}, testcase.WithoutSchema())
}

type cycleLeft struct {
	orm.Model
	Right orm.FK[cycleRight] `foundry:"ForeignKey,null,blank,on_delete=PROTECT"`
}
type cycleRight struct {
	orm.Model
	Left orm.FK[cycleLeft] `foundry:"ForeignKey,null,blank,on_delete=PROTECT"`
}

func TestParityCyclicForeignKeys(t *testing.T) {
	orm.Register[cycleLeft]()
	orm.Register[cycleRight]()
	l, _ := orm.SchemaFor[cycleLeft]()
	r, _ := orm.SchemaFor[cycleRight]()
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		a := &cycleLeft{}
		must(t, orm.Create(ctx, a))
		b := &cycleRight{}
		must(t, b.Left.Set(a))
		must(t, orm.Create(ctx, b))
		must(t, a.Right.Set(b))
		must(t, orm.Save(ctx, a))
		dangling := &cycleRight{}
		must(t, dangling.Left.Set(&cycleLeft{Model: orm.Model{ID: 999}}))
		if err := orm.Create(ctx, dangling); err == nil {
			t.Error("the right foreign key is not enforced")
		}
		bad := &cycleLeft{}
		must(t, bad.Right.Set(&cycleRight{Model: orm.Model{ID: 999}}))
		if err := orm.Create(ctx, bad); err == nil {
			t.Error("the deferred foreign key is not enforced")
		}
		restore := orm.SetDatabase(env.DB)
		defer restore()
		var out, errOut bytes.Buffer
		if code := cli.Main(ctx, &cli.Env{Settings: &conf.Settings{}, Out: &out, Err: &errOut}, []string{"flush", "--no-input"}); code != 0 {
			t.Errorf("flush: %d %s %s", code, out.String(), errOut.String())
		}
	}, testcase.WithModels(l, r))
}

func TestParityCyclicForeignKeysMigrateZero(t *testing.T) {
	l, _ := orm.SchemaFor[cycleLeft]()
	r, _ := orm.SchemaFor[cycleRight]()
	all := []*migrations.Migration{{App: "cy", Name: "0001_initial", Operations: migrations.Detect([]orm.SchemaModel{l, r}, migrations.NewState())}}
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		_, err := migrations.Apply(env.Ctx, env.DB, all)
		must(t, err)
		_, _, err = migrations.MigrateTo(env.Ctx, env.DB, all, "cy", migrations.Zero, migrations.ApplyOptions{})
		must(t, err)
		_, err = migrations.Apply(env.Ctx, env.DB, all)
		must(t, err)
	}, testcase.WithoutSchema())
}
