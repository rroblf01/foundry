package query_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/query"
)

func TestSQLiteWindowSQLOracle(t *testing.T) {
	sqlitePath, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 oracle not available")
	}
	path := filepath.Join(t.TempDir(), "window.db")
	setup := `CREATE TABLE window_items (id INTEGER PRIMARY KEY, grp TEXT, val INTEGER);
INSERT INTO window_items (id, grp, val) VALUES (1, 'a', 10), (2, 'a', 20), (3, 'b', 5);`
	if output, err := exec.Command(sqlitePath, path, setup).CombinedOutput(); err != nil {
		t.Fatalf("setup: %v\n%s", err, output)
	}
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	stmt := &query.Select{
		Columns: []query.SelectColumn{
			{Expr: query.Column{Name: "id"}, Alias: "id"},
			{Expr: query.Column{Name: "grp"}, Alias: "grp"},
			{Expr: query.Column{Name: "val"}, Alias: "val"},
			{Expr: query.Window{
				Expr:        query.Func{Name: "ROW_NUMBER"},
				PartitionBy: []query.Expr{query.Column{Name: "grp"}},
				OrderBy:     []query.Order{{Expr: query.Column{Name: "val"}}},
			}, Alias: "rn"},
			{Expr: query.Window{
				Expr:    query.Func{Name: "RANK"},
				OrderBy: []query.Order{{Expr: query.Column{Name: "val"}, NullsLast: true}},
			}, Alias: "rank"},
			{Expr: query.Window{
				Expr:    query.Func{Name: "DENSE_RANK"},
				OrderBy: []query.Order{{Expr: query.Column{Name: "val"}}},
			}, Alias: "dense"},
			{Expr: query.Window{
				Expr:        query.Func{Name: "SUM", Args: []query.Expr{query.Column{Name: "val"}}},
				PartitionBy: []query.Expr{query.Column{Name: "grp"}},
			}, Alias: "total"},
		},
		From:    query.Table{Name: "window_items"},
		OrderBy: []query.Order{{Expr: query.Column{Name: "id"}}},
	}
	sql, _, err := query.Compile(connection.Dialect(), stmt)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ROW_NUMBER() OVER", "RANK() OVER", "DENSE_RANK() OVER", "SUM(", "PARTITION BY", "NULLS LAST"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL missing %q:\n%s", want, sql)
		}
	}
	output, err := exec.Command(sqlitePath, path, sql).CombinedOutput()
	if err != nil {
		t.Fatalf("query: %v\nSQL:\n%s\n%s", err, sql, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != 3 {
		t.Fatalf("rows = %q", lines)
	}
	if lines[0] != "1|a|10|1|2|2|30" || lines[1] != "2|a|20|2|3|3|30" || lines[2] != "3|b|5|1|1|1|5" {
		t.Fatalf("result = %q", lines)
	}
}
