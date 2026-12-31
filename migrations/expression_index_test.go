package migrations

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/orm"
)

type exprDoc struct {
	orm.Model
	Title string `foundry:"CharField,max_length=40"`
	Slug  string `foundry:"CharField,max_length=40"`
	Score int    `foundry:"IntegerField,default=0"`
}

func (exprDoc) Meta() orm.Meta {
	return orm.Meta{
		TableName: "expr_docs",
		AppLabel:  "exprapp",
		Indexes: []orm.Index{
			{Name: "expr_docs_title", Expressions: []string{"LOWER(title)"}, Unique: true},
			{Name: "expr_docs_mix", Expressions: []string{"score", "LOWER(slug) DESC"}},
		},
		Constraints: []orm.Constraint{{Name: "expr_docs_slug", Expressions: []string{"UPPER(slug)"}}},
	}
}

func init() { _ = orm.TryRegister[exprDoc]() }

func TestExpressionIndexMigrations(t *testing.T) {
	schema, err := orm.SchemaFor[exprDoc]()
	if err != nil {
		t.Fatal(err)
	}
	detect := func(current orm.SchemaModel, applied ...*Migration) []Operation {
		t.Helper()
		state, err := StateFrom(applied)
		if err != nil {
			t.Fatal(err)
		}
		return Detect([]orm.SchemaModel{current}, state)
	}
	first := &Migration{App: "exprapp", Name: "0001_initial", Operations: detect(schema)}
	source, err := Generate("exprapp", "0001_initial", first.Operations)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Expressions: []string{"LOWER(title)"}`, `Expressions: []string{"UPPER(slug)"}`} {
		if !strings.Contains(string(source), want) {
			t.Errorf("generated source lacks %s:\n%s", want, source)
		}
	}
	if again := detect(schema, first); len(again) != 0 {
		t.Fatalf("detection is not stable: %#v", again)
	}

	// Renaming a column follows it into the expressions.
	renamedSchema := schema
	renamedSchema.Fields = append([]orm.SchemaField(nil), schema.Fields...)
	for i := range renamedSchema.Fields {
		if renamedSchema.Fields[i].Name == "Title" {
			renamedSchema.Fields[i].Name, renamedSchema.Fields[i].Column = "Heading", "heading"
		}
	}
	renamedSchema.Indexes = append([]orm.SchemaIndex(nil), schema.Indexes...)
	renamedSchema.Indexes[0].Expressions = []string{"LOWER(heading)"}
	rename := &Migration{App: "exprapp", Name: "0002_rename",
		Dependencies: []Dependency{{App: "exprapp", Name: "0001_initial"}},
		Operations:   []Operation{RenameField{Model: "exprDoc", From: "Title", To: "Heading", NewColumn: "heading"}}}
	if again := detect(renamedSchema, first, rename); len(again) != 0 {
		t.Fatalf("after the rename: %#v", again)
	}

	// Removing a column drops the expression indexes over it first.
	smaller := renamedSchema
	smaller.Fields = nil
	for _, field := range renamedSchema.Fields {
		if field.Name != "Slug" {
			smaller.Fields = append(smaller.Fields, field)
		}
	}
	smaller.Indexes = []orm.SchemaIndex{renamedSchema.Indexes[0], {Name: "expr_docs_mix", Expressions: []string{"score + 1"}}}
	smaller.Constraints = nil
	operations := detect(smaller, first, rename)
	removed := false
	for _, operation := range operations {
		switch operation.(type) {
		case RemoveField:
			removed = true
		case DeleteIndex, RemoveConstraint:
			if removed {
				t.Errorf("index dropped after the column: %#v", operations)
			}
		}
	}
	shrink := &Migration{App: "exprapp", Name: "0003_shrink",
		Dependencies: []Dependency{{App: "exprapp", Name: "0002_rename"}}, Operations: operations}
	if again := detect(smaller, first, rename, shrink); len(again) != 0 {
		t.Fatalf("after shrinking: %#v", again)
	}
	all := []*Migration{first, rename, shrink}

	check := func(t *testing.T, connection db.DB) {
		ctx := context.Background()
		t.Cleanup(orm.SetDatabase(connection))
		migrate := func(target string) {
			t.Helper()
			if _, _, err := MigrateTo(ctx, connection, all, "exprapp", target, ApplyOptions{}); err != nil {
				t.Fatalf("migrate %s: %v", target, err)
			}
		}
		insert := func(statement string, accepted bool) {
			t.Helper()
			if _, err := connection.Exec(ctx, statement); (err == nil) != accepted {
				t.Fatalf("%s: err = %v, accepted = %v", statement, err, accepted)
			}
		}
		migrate("0001")
		insert(`INSERT INTO expr_docs (title, slug, score) VALUES ('Go', 'a', 1)`, true)
		insert(`INSERT INTO expr_docs (title, slug, score) VALUES ('GO', 'b', 1)`, false)
		insert(`INSERT INTO expr_docs (title, slug, score) VALUES ('Rust', 'A', 1)`, false)
		migrate("0002")
		insert(`INSERT INTO expr_docs (heading, slug, score) VALUES ('gO', 'c', 1)`, false)
		insert(`INSERT INTO expr_docs (heading, slug, score) VALUES ('c', 'c', 1)`, true)
		migrate("0003")
		insert(`INSERT INTO expr_docs (heading, score) VALUES ('GO', 1)`, false)
		insert(`INSERT INTO expr_docs (heading, score) VALUES ('d', 1)`, true)
		if _, err := connection.Exec(ctx, `DELETE FROM expr_docs`); err != nil {
			t.Fatal(err)
		}
		migrate("0001") // reversing restores the column and its indexes
		insert(`INSERT INTO expr_docs (title, slug, score) VALUES ('Go', 'a', 1)`, true)
		insert(`INSERT INTO expr_docs (title, slug, score) VALUES ('Zig', 'A', 1)`, false)
		migrate(Zero)
	}
	clean := func(t *testing.T, connection db.DB) {
		t.Helper()
		t.Cleanup(func() { _ = connection.Close() })
		for _, statement := range []string{`DROP TABLE IF EXISTS expr_docs`, `DROP TABLE IF EXISTS foundry_migrations`} {
			if _, err := connection.Exec(context.Background(), statement); err != nil {
				t.Fatal(err)
			}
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
		clean(t, connection)
		check(t, connection)
	})
	for name, variable := range map[string]string{"mysql8": "TEST_MYSQL8_URL", "mariadb": "TEST_MYSQL_URL"} {
		t.Run(name, func(t *testing.T) {
			url := os.Getenv(variable)
			if url == "" {
				t.Skip(variable + " not set")
			}
			ctx := context.Background()
			connection, err := mysql.OpenDSN(ctx, url)
			if err != nil {
				t.Fatal(err)
			}
			clean(t, connection)
			var version string
			rows, err := connection.Query(ctx, "SELECT VERSION()")
			if err != nil {
				t.Fatal(err)
			}
			if rows.Next() {
				err = rows.Scan(&version)
			}
			rows.Close()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(version, "MariaDB") {
				check(t, connection)
				return
			}
			t.Cleanup(orm.SetDatabase(connection))
			_, _, err = MigrateTo(ctx, connection, all, "exprapp", "0001", ApplyOptions{})
			if err == nil || !strings.Contains(err.Error(), "MariaDB does not support expression index") {
				t.Fatalf("MariaDB: err = %v", err)
			}
			if _, err := connection.Exec(ctx, "SELECT 1 FROM expr_docs"); err == nil {
				t.Fatal("MariaDB: the table was left behind")
			}
		})
	}
}
