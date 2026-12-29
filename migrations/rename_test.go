package migrations

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func renameSchema(model, table, field, column string) []orm.SchemaModel {
	return []orm.SchemaModel{
		{Name: "Owner", Table: "rn_owner", Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		}},
		{Name: model, Table: table, Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: field, Column: column, Type: "CharField", SQLType: "varchar(50)", Unique: true},
			{Name: "Owner", Column: "owner_id", Type: "ForeignKey", SQLType: "bigint", TargetTable: "rn_owner", TargetColumn: "id", OnDelete: "CASCADE"},
		}},
	}
}

func TestRenamesKeepData(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "rename.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	exec := func(statement string) {
		t.Helper()
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	initial := &Migration{App: "rn", Name: "0001_initial", Operations: Detect(renameSchema("Book", "rn_book", "Title", "title"), NewState())}
	if _, err := Apply(ctx, connection, []*Migration{initial}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO rn_owner (id) VALUES (1)`)
	exec(`INSERT INTO rn_book (title, owner_id) VALUES ('Dune', 1)`)

	state, err := StateFrom([]*Migration{initial})
	if err != nil {
		t.Fatal(err)
	}
	// Both the model and one of its fields were renamed.
	current := renameSchema("Volume", "rn_volume", "Name", "name")
	env := &cli.Env{Out: &bytes.Buffer{}, In: strings.NewReader("y\n")}
	if got := DetectModelRenames(current, state); len(got) != 0 {
		t.Fatalf("model with a renamed field offered as a rename: %v", got)
	}
	// So the model goes first, in its own migration, then the field.
	first := renameSchema("Volume", "rn_volume", "Title", "title")
	renames, next, err := confirmRenames(env, makeMigrationsOptions{}, first, state)
	if err != nil || len(renames) != 1 {
		t.Fatalf("model renames = %v, %v", renames, err)
	}
	second := &Migration{App: "rn", Name: "0002_volume", Dependencies: []Dependency{{App: "rn", Name: "0001_initial"}},
		Operations: append(renames, Detect(first, next)...)}
	state, err = StateFrom([]*Migration{initial, second})
	if err != nil {
		t.Fatal(err)
	}
	if rest := Detect(first, state); len(rest) != 0 {
		t.Fatalf("changes left after the rename: %v", describe(rest))
	}
	env.In = strings.NewReader("yes\n")
	renames, next, err = confirmRenames(env, makeMigrationsOptions{}, current, state)
	if err != nil || len(renames) != 1 {
		t.Fatalf("field renames = %v, %v", renames, err)
	}
	third := &Migration{App: "rn", Name: "0003_name", Dependencies: []Dependency{{App: "rn", Name: "0002_volume"}},
		Operations: append(renames, Detect(current, next)...)}
	all := []*Migration{initial, second, third}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatalf("apply %v: %v", describe(third.Operations), err)
	}
	read := func(query string) string {
		t.Helper()
		rows, err := connection.Query(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var value string
		if rows.Next() {
			if err := rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
		}
		return value
	}
	if got := read(`SELECT name FROM rn_volume`); got != "Dune" {
		t.Fatalf("data after rename = %q", got)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO rn_volume (name, owner_id) VALUES ('Dune', 1)`); err == nil {
		t.Fatal("unique constraint lost in the rename")
	}
	if _, _, err := MigrateTo(ctx, connection, all, "rn", "0001", ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := read(`SELECT title FROM rn_book`); got != "Dune" {
		t.Fatalf("data after unapply = %q", got)
	}
}

func describe(operations []Operation) []string {
	var out []string
	for _, operation := range operations {
		out = append(out, operation.Describe())
	}
	return out
}

func TestRenameNeedsConfirmation(t *testing.T) {
	state := NewState()
	if err := state.Apply(Detect(renameSchema("Book", "rn_book", "Title", "title"), NewState())); err != nil {
		t.Fatal(err)
	}
	current := renameSchema("Book", "rn_book", "Name", "name")
	var out bytes.Buffer
	for label, tc := range map[string]struct {
		in      string
		options makeMigrationsOptions
		want    int
	}{
		"declined": {in: "n\n", want: 0},
		"no input": {in: "y\n", options: makeMigrationsOptions{noInput: true}, want: 0},
		"flag":     {options: makeMigrationsOptions{noInput: true, renames: []string{"Book.Title:Name"}}, want: 1},
	} {
		env := &cli.Env{Out: &out, In: strings.NewReader(tc.in)}
		renames, _, err := confirmRenames(env, tc.options, current, state)
		if err != nil || len(renames) != tc.want {
			t.Errorf("%s: renames = %v, %v", label, renames, err)
		}
	}
	if !strings.Contains(out.String(), "--rename Book.Title:Name") {
		t.Errorf("no hint in %q", out.String())
	}
}
