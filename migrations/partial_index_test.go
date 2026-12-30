package migrations

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/orm"
)

type partialPlan struct {
	orm.Model
	Owner int    `foundry:"IntegerField"`
	State string `foundry:"CharField,max_length=20"`
}

func (partialPlan) Meta() orm.Meta {
	return orm.Meta{
		TableName: "partial_plans",
		AppLabel:  "partialapp",
		Indexes:   []orm.Index{{Fields: []string{"-Owner"}, Condition: "owner > 0"}},
		Constraints: []orm.Constraint{{
			Name: "one_active_plan", Fields: []string{"Owner"}, Condition: "state = 'active'",
		}},
	}
}

func init() { _ = orm.TryRegister[partialPlan]() }

func TestPartialConstraintMigration(t *testing.T) {
	schema, err := orm.SchemaFor[partialPlan]()
	if err != nil {
		t.Fatal(err)
	}
	operations := Detect([]orm.SchemaModel{schema}, NewState())
	source, err := Generate("partialapp", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Condition: "state = 'active'"`, `Condition: "owner > 0"`, `Descending: []string{"owner"}`} {
		if !strings.Contains(string(source), want) {
			t.Errorf("generated source lacks %s:\n%s", want, source)
		}
	}
	state := NewState()
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if again := Detect([]orm.SchemaModel{schema}, state); len(again) != 0 {
		t.Fatalf("detection is not stable: %#v", again)
	}

	initial := &Migration{App: "partialapp", Name: "0001_initial", Operations: operations}
	drop := &Migration{App: "partialapp", Name: "0002_drop",
		Dependencies: []Dependency{{App: "partialapp", Name: "0001_initial"}},
		Operations:   []Operation{RemoveConstraint{Model: "partialPlan", Name: "one_active_plan"}}}
	all := []*Migration{initial, drop}
	check := func(t *testing.T, connection db.DB, insert string) {
		t.Helper()
		ctx := context.Background()
		exec := func() error {
			_, err := connection.Exec(ctx, insert)
			return err
		}
		migrate := func(target string) {
			t.Helper()
			if _, _, err := MigrateTo(ctx, connection, all, "partialapp", target, ApplyOptions{}); err != nil {
				t.Fatalf("migrate %s: %v", target, err)
			}
		}
		migrate("0001")
		if err := exec(); err != nil {
			t.Fatal(err)
		}
		if err := exec(); err == nil {
			t.Fatal("second active plan must be rejected")
		}
		migrate("0002")
		if err := exec(); err != nil {
			t.Fatalf("constraint was not removed: %v", err)
		}
		if _, err := connection.Exec(ctx, `DELETE FROM partial_plans`); err != nil {
			t.Fatal(err)
		}
		migrate("0001") // reversing the removal restores the condition
		if err := exec(); err != nil {
			t.Fatal(err)
		}
		if err := exec(); err == nil {
			t.Fatal("constraint was not restored")
		}
		migrate(Zero)
	}
	insert := `INSERT INTO partial_plans (owner, state) VALUES (1, 'active')`
	t.Run("sqlite", func(t *testing.T) { check(t, unapplyDB(t), insert) })
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		ctx := context.Background()
		connection, err := postgres.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		t.Cleanup(orm.SetDatabase(connection))
		for _, statement := range []string{
			`DROP TABLE IF EXISTS partial_plans`,
			`DROP TABLE IF EXISTS foundry_migrations`,
		} {
			if _, err := connection.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		check(t, connection, insert)
	})
}
