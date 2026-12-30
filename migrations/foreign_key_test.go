package migrations

import (
	"context"
	"go/parser"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/orm"
)

type ckfOrder struct {
	orm.Model
	Tenant int64 `foundry:"IntegerField"`
	Number int64 `foundry:"IntegerField"`
}

func (ckfOrder) Meta() orm.Meta {
	return orm.Meta{TableName: "ckf_orders", UniqueTogether: [][]string{{"Tenant", "Number"}}}
}

// ckfLine sorts before ckfOrder, so the key must wait for its target table.
type ckfLine struct {
	orm.Model
	Tenant int64 `foundry:"IntegerField"`
	Order  int64 `foundry:"IntegerField"`
}

func (ckfLine) Meta() orm.Meta {
	return orm.Meta{TableName: "ckf_lines", Constraints: []orm.Constraint{{
		Name: "ckf_line_order", Fields: []string{"Tenant", "Order"},
		To: "ckfOrder", ToFields: []string{"Tenant", "Number"}, OnDelete: "CASCADE",
	}}}
}

func init() {
	_ = orm.TryRegister[ckfOrder]()
	_ = orm.TryRegister[ckfLine]()
}

func TestCompositeForeignKeyMigration(t *testing.T) {
	lines, err := orm.SchemaFor[ckfLine]()
	if err != nil {
		t.Fatal(err)
	}
	orders, err := orm.SchemaFor[ckfOrder]()
	if err != nil {
		t.Fatal(err)
	}
	models := []orm.SchemaModel{lines, orders}
	state := NewState()
	operations := Detect(models, state)
	last, ok := operations[len(operations)-1].(AddConstraint)
	if !ok {
		t.Fatalf("operations = %#v", operations)
	}
	key, ok := last.Constraint.(ForeignKeyConstraint)
	if !ok || key.ToTable != "ckf_orders" || strings.Join(key.ToColumns, ",") != "tenant,number" {
		t.Fatalf("constraint = %#v", last.Constraint)
	}
	literal, err := operationLiteral(last)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseExpr(literal); err != nil {
		t.Fatalf("%s: %v", literal, err)
	}

	check := func(t *testing.T, connection db.DB) {
		ctx := context.Background()
		drop := func() {
			for _, table := range []string{"ckf_lines", "ckf_orders", "foundry_migrations"} {
				_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
			}
		}
		drop()
		t.Cleanup(drop)
		set := []*Migration{{App: "ckf", Name: "0001_initial", Operations: operations}}
		if _, err := ApplyWithOptions(ctx, connection, set, ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		applied := NewState()
		if err := applied.Apply(operations); err != nil {
			t.Fatal(err)
		}
		if again := Detect(models, applied); len(again) != 0 {
			t.Fatalf("unstable detection: %#v", again)
		}
		run := func(statement string) error {
			_, err := connection.Exec(ctx, statement)
			return err
		}
		if err := run("INSERT INTO ckf_orders (tenant, number) VALUES (1, 7)"); err != nil {
			t.Fatal(err)
		}
		order := connection.Dialect().QuoteIdent("order")
		if err := run("INSERT INTO ckf_lines (tenant, " + order + ") VALUES (1, 8)"); err == nil {
			t.Fatal("dangling composite key accepted")
		}
		if err := run("INSERT INTO ckf_lines (tenant, " + order + ") VALUES (1, 7)"); err != nil {
			t.Fatal(err)
		}
		if err := run("DELETE FROM ckf_orders"); err != nil {
			t.Fatal(err)
		}
		rows, err := connection.Query(ctx, "SELECT COUNT(*) FROM ckf_lines")
		if err != nil {
			t.Fatal(err)
		}
		var count int
		for rows.Next() {
			if err := rows.Scan(&count); err != nil {
				t.Fatal(err)
			}
		}
		_ = rows.Close()
		if count != 0 {
			t.Fatalf("cascade left %d rows", count)
		}
		// Removing and unapplying the constraint.
		remove := &Migration{App: "ckf", Name: "0002_drop",
			Dependencies: []Dependency{{App: "ckf", Name: "0001_initial"}},
			Operations:   []Operation{RemoveConstraint{Model: "ckfLine", Name: "ckf_line_order"}}}
		set = append(set, remove)
		if _, err := ApplyWithOptions(ctx, connection, set, ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := run("INSERT INTO ckf_lines (tenant, " + order + ") VALUES (9, 9)"); err != nil {
			t.Fatal(err)
		}
		if err := run("DELETE FROM ckf_lines"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := MigrateTo(ctx, connection, set, "ckf", "0001_initial", ApplyOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := run("INSERT INTO ckf_lines (tenant, " + order + ") VALUES (9, 9)"); err == nil {
			t.Fatal("unapply did not restore the key")
		}
	}
	t.Run("sqlite", func(t *testing.T) { check(t, unapplyDB(t)) })
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		connection, err := postgres.OpenDSN(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		t.Cleanup(orm.SetDatabase(connection))
		check(t, connection)
	})
	t.Run("mysql", func(t *testing.T) {
		url := os.Getenv("TEST_MYSQL_URL")
		if url == "" {
			t.Skip("TEST_MYSQL_URL not set")
		}
		connection, err := mysql.OpenDSN(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		t.Cleanup(orm.SetDatabase(connection))
		check(t, connection)
	})
}
