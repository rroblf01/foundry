package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func rawSelectFixture(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "raw-select.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT, age INTEGER)`,
		`CREATE TABLE tags (id INTEGER PRIMARY KEY, person_id INTEGER, title TEXT)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, values := range [][]any{
		{int64(1), "Ada", int64(36)},
		{int64(2), "Bob", int64(41)},
		{int64(3), "Cyd", int64(36)},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO people (id, name, age) VALUES (?, ?, ?)`, values...); err != nil {
			t.Fatal(err)
		}
	}
	for _, values := range [][]any{
		{int64(1), int64(1), "math"},
		{int64(2), int64(2), "go"},
		{int64(3), int64(2), "sql"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO tags (id, person_id, title) VALUES (?, ?, ?)`, values...); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func scanRawRows(t *testing.T, rows interface {
	Columns() []string
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}) ([]string, [][]any) {
	t.Helper()
	defer rows.Close()
	columns := rows.Columns()
	var out [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		out = append(out, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return columns, out
}

func TestRawSelectProjectionFilterOrderLimit(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT name, age FROM people WHERE age >= ? ORDER BY age DESC, name ASC LIMIT 3`, int64(36))
	if err != nil {
		t.Fatal(err)
	}
	columns, values := scanRawRows(t, rows)
	if strings.Join(columns, ",") != "name,age" {
		t.Fatalf("columns = %v", columns)
	}
	if len(values) != 3 {
		t.Fatalf("rows = %d, want 3", len(values))
	}
	if values[0][0] != "Bob" || values[0][1] != int64(41) {
		t.Fatalf("first row = %v", values[0])
	}
}

func TestRawSelectStarExpansion(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(), `SELECT * FROM people ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	columns, values := scanRawRows(t, rows)
	if strings.Join(columns, ",") != "id,name,age" {
		t.Fatalf("columns = %v", columns)
	}
	if len(values) != 3 || values[2][1] != "Cyd" {
		t.Fatalf("rows = %v", values)
	}
}

func TestRawSelectAggregateAlias(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT COUNT(*) AS n, SUM(age) AS total FROM people`)
	if err != nil {
		t.Fatal(err)
	}
	columns, values := scanRawRows(t, rows)
	if strings.Join(columns, ",") != "n,total" {
		t.Fatalf("columns = %v", columns)
	}
	if len(values) != 1 || values[0][0] != int64(3) || values[0][1] != int64(113) {
		t.Fatalf("values = %v", values)
	}
}

func TestRawSelectGroupBy(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT age, COUNT(*) AS n FROM people GROUP BY age ORDER BY age`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 2 || values[0][0] != int64(36) || values[0][1] != int64(2) {
		t.Fatalf("values = %v", values)
	}
}

func TestRawSelectJoin(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT p.name, t.title FROM people p JOIN tags t ON t.person_id = p.id ORDER BY t.id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 3 {
		t.Fatalf("rows = %v", values)
	}
	if values[0][0] != "Ada" || values[0][1] != "math" {
		t.Fatalf("first row = %v", values[0])
	}

	rows, err = db.Query(context.Background(),
		`SELECT p.name, t.title FROM people p LEFT JOIN tags t ON t.person_id = p.id ORDER BY p.id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 4 || values[3][1] != nil {
		t.Fatalf("left join = %v", values)
	}
}

func TestRawSelectDistinctAndAliases(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT DISTINCT age AS years FROM people ORDER BY years`)
	if err != nil {
		t.Fatal(err)
	}
	columns, values := scanRawRows(t, rows)
	if strings.Join(columns, ",") != "years" || len(values) != 2 {
		t.Fatalf("columns=%v values=%v", columns, values)
	}
}

func TestRawSelectLiteralWithoutFrom(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(), `SELECT 1 + 2 AS answer`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 1 {
		t.Fatalf("values = %v", values)
	}
	if number, ok := numericValue(values[0][0]); !ok || number != 3 {
		t.Fatalf("value = %v (%T)", values[0][0], values[0][0])
	}
}

func TestRawSelectTransaction(t *testing.T) {
	db := rawSelectFixture(t)
	tx, err := db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	rows, err := tx.Query(context.Background(), `SELECT name FROM people WHERE id = ?`, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Ada" {
		t.Fatalf("values = %v", values)
	}
}

func TestRawSelectParameterisedLimit(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(), `SELECT name FROM people ORDER BY id LIMIT ? OFFSET ?`,
		int64(2), int64(1))
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 2 || values[0][0] != "Bob" {
		t.Fatalf("values = %v", values)
	}
}

func TestRawSelectUnsupportedClauses(t *testing.T) {
	db := rawSelectFixture(t)
	cases := []string{
		`SELECT * FROM people RIGHT JOIN tags ON tags.person_id = people.id`,
		`WITH dup AS (SELECT 1), dup AS (SELECT 2) SELECT * FROM dup`,
	}
	for _, statement := range cases {
		if _, err := db.Query(context.Background(), statement, int64(1)); err == nil {
			t.Errorf("%q unexpectedly succeeded", statement)
		}
	}
}

func TestRawIndexDDL(t *testing.T) {
	db := rawSelectFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE INDEX idx_people_age ON people (age)`); err != nil {
		t.Fatal(err)
	}
	indexes, err := db.indexesFor("people")
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 1 || indexes[0].Name != "idx_people_age" || indexes[0].Unique {
		t.Fatalf("indexes = %+v", indexes)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX IF NOT EXISTS idx_people_age ON people (age)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE UNIQUE INDEX idx_people_name ON people (name)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DROP INDEX idx_people_age`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DROP INDEX IF EXISTS idx_people_age`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DROP INDEX idx_people_missing`); err == nil {
		t.Fatal("dropping a missing index succeeded")
	}
}

func TestRawSelectHaving(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT age, COUNT(*) AS n FROM people GROUP BY age HAVING COUNT(*) > 1 ORDER BY age`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != int64(36) || values[0][1] != int64(2) {
		t.Fatalf("values = %v", values)
	}
}

func TestRawSelectScalarAndInSubqueries(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT p.name, (SELECT COUNT(*) FROM tags t WHERE t.person_id = p.id) AS n
		 FROM people p ORDER BY p.id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 3 || values[0][1] != int64(1) || values[1][1] != int64(2) || values[2][1] != int64(0) {
		t.Fatalf("values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`SELECT name FROM people WHERE id IN (SELECT person_id FROM tags) ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 2 || values[0][0] != "Ada" || values[1][0] != "Bob" {
		t.Fatalf("IN values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`SELECT name FROM people WHERE id NOT IN (SELECT person_id FROM tags) ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Cyd" {
		t.Fatalf("NOT IN values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`SELECT name FROM people WHERE age = (SELECT MAX(age) FROM people)`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Bob" {
		t.Fatalf("scalar compare values = %v", values)
	}
}

func TestRawSelectCTE(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`WITH adults AS (SELECT id, name FROM people WHERE age > 40)
		 SELECT name FROM adults ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Bob" {
		t.Fatalf("values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`WITH counts(n) AS (SELECT COUNT(*) FROM people) SELECT n FROM counts`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != int64(3) {
		t.Fatalf("column alias values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`WITH adults AS (SELECT * FROM people WHERE age > 40),
		      names AS (SELECT name FROM adults)
		 SELECT name FROM names`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Bob" {
		t.Fatalf("chained CTE values = %v", values)
	}
}

func TestRawSelectDerivedTable(t *testing.T) {
	db := rawSelectFixture(t)
	rows, err := db.Query(context.Background(),
		`SELECT x.name FROM (SELECT name, age FROM people WHERE age > 40) AS x`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	if len(values) != 1 || values[0][0] != "Bob" {
		t.Fatalf("values = %v", values)
	}

	rows, err = db.Query(context.Background(),
		`SELECT p.name, x.total FROM people p
		 JOIN (SELECT person_id, COUNT(*) AS total FROM tags GROUP BY person_id) AS x
		   ON x.person_id = p.id ORDER BY p.id`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 2 || values[0][1] != int64(1) || values[1][1] != int64(2) {
		t.Fatalf("join values = %v", values)
	}
}

func TestRawSelectRecursiveCTE(t *testing.T) {
	db := rawSelectFixture(t)
	ctx := context.Background()

	rows, err := db.Query(ctx,
		`WITH RECURSIVE nums(n) AS (
		   SELECT 1
		   UNION ALL
		   SELECT n + 1 FROM nums WHERE n < 5
		 ) SELECT n FROM nums ORDER BY n`)
	if err != nil {
		t.Fatal(err)
	}
	_, values := scanRawRows(t, rows)
	want := []int64{1, 2, 3, 4, 5}
	if len(values) != len(want) {
		t.Fatalf("values = %v", values)
	}
	for i := range want {
		if rawInt(values[i][0]) != want[i] {
			t.Fatalf("values = %v", values)
		}
	}

	// UNION (not ALL) eliminates duplicate rows.
	rows, err = db.Query(ctx,
		`WITH RECURSIVE t(x) AS (
		   SELECT 1
		   UNION
		   SELECT x + 1 FROM t WHERE x < 3
		 ) SELECT x FROM t ORDER BY x`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 3 || rawInt(values[0][0]) != 1 || rawInt(values[2][0]) != 3 {
		t.Fatalf("union values = %v", values)
	}

	// A non-recursive WITH RECURSIVE body still uses the CTE machinery.
	rows, err = db.Query(ctx, `WITH RECURSIVE one(n) AS (SELECT 7) SELECT n FROM one`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 1 || rawInt(values[0][0]) != 7 {
		t.Fatalf("plain recursive CTE values = %v", values)
	}

	// The recursive CTE can be joined and filtered like a table.
	rows, err = db.Query(ctx,
		`WITH RECURSIVE nums(n) AS (
		   SELECT 1 UNION ALL SELECT n + 1 FROM nums WHERE n < 4
		 ) SELECT p.name FROM nums JOIN people p ON p.id = nums.n ORDER BY nums.n`)
	if err != nil {
		t.Fatal(err)
	}
	_, values = scanRawRows(t, rows)
	if len(values) != 3 || values[0][0] != "Ada" || values[2][0] != "Cyd" {
		t.Fatalf("join values = %v", values)
	}
}

func TestRawSelectRecursiveCTEOracle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recursive-oracle.db")
	runSQL(t, path,
		`CREATE TABLE tree (id INTEGER PRIMARY KEY, parent_id INTEGER, name TEXT)`,
		`INSERT INTO tree VALUES (1, NULL, 'root'), (2, 1, 'a'), (3, 1, 'b'), (4, 2, 'a1'), (5, 4, 'a11')`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	queries := []string{
		`WITH RECURSIVE nums(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM nums WHERE n < 5) SELECT n FROM nums ORDER BY n`,
		`WITH RECURSIVE nums(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM nums WHERE n < 5) SELECT n FROM nums ORDER BY n DESC LIMIT 2 OFFSET 1`,
		`WITH RECURSIVE subtree(id, name) AS (
		   SELECT id, name FROM tree WHERE id = 1
		   UNION ALL
		   SELECT tree.id, tree.name FROM tree JOIN subtree ON tree.parent_id = subtree.id
		 ) SELECT id, name FROM subtree ORDER BY id`,
		`WITH RECURSIVE t(x) AS (SELECT 1 UNION SELECT x + 1 FROM t WHERE x < 4) SELECT x FROM t ORDER BY x`,
	}
	for _, query := range queries {
		rows, err := db.Query(ctx, query)
		if err != nil {
			t.Fatalf("query %q: %v", query, err)
		}
		columns, values := scanRawRows(t, rows)
		got := formatRawRows(columns, values)
		want := querySQL(t, path, query)
		if got != want {
			t.Fatalf("query %q\n got: %q\nwant: %q", query, got, want)
		}
	}
}

func TestRawSelectRecursiveCTEBounds(t *testing.T) {
	db := rawSelectFixture(t)
	ctx := context.Background()
	if _, err := db.Query(ctx,
		`WITH RECURSIVE inf(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM inf) SELECT n FROM inf`); err == nil {
		t.Fatal("unbounded recursion did not fail")
	}
	if _, err := db.Query(ctx,
		`WITH RECURSIVE bad(a, b) AS (SELECT 1 UNION ALL SELECT a FROM bad WHERE a < 2) SELECT * FROM bad`); err == nil {
		t.Fatal("column-count change did not fail")
	}
}

func rawInt(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	default:
		return -1
	}
}

func formatRawRows(columns []string, values [][]any) string {
	lines := make([]string, 0, len(values))
	for _, row := range values {
		cells := make([]string, len(row))
		for i, value := range row {
			switch typed := value.(type) {
			case nil:
				cells[i] = ""
			case string:
				cells[i] = typed
			case int64:
				cells[i] = strconv.FormatInt(typed, 10)
			case float64:
				cells[i] = strconv.FormatFloat(typed, 'g', -1, 64)
			default:
				cells[i] = fmt.Sprint(value)
			}
		}
		lines = append(lines, strings.Join(cells, "|"))
	}
	_ = columns
	return strings.Join(lines, "\n")
}
