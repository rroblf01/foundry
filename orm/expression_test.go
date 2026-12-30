package orm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type exprItem struct {
	Model
	Name  string `foundry:"CharField,max_length=40"`
	Stars int    `foundry:"IntegerField"`
}

func (exprItem) Meta() Meta { return Meta{TableName: "expr_items", Ordering: []string{"id"}} }

func init() { _ = TryRegister[exprItem]() }

// onBackends runs check against SQLite and, when configured, PostgreSQL and
// MySQL, with the given tables recreated.
func onBackends(t *testing.T, tables []string, create func(serial string) []string, check func(t *testing.T, connection db.DB)) {
	t.Helper()
	ctx := context.Background()
	run := func(t *testing.T, connection db.DB, serial string) {
		t.Cleanup(func() { _ = connection.Close() })
		drop := func() {
			for _, table := range tables {
				_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+table)
			}
		}
		drop()
		t.Cleanup(drop)
		t.Cleanup(SetDatabase(connection))
		for _, statement := range create(serial) {
			if _, err := connection.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		check(t, connection)
	}
	t.Run("sqlite", func(t *testing.T) {
		connection, err := sqlite.Open(filepath.Join(t.TempDir(), "backends.db"))
		if err != nil {
			t.Fatal(err)
		}
		run(t, connection, "INTEGER PRIMARY KEY")
	})
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		connection, err := postgres.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		run(t, connection, "BIGSERIAL PRIMARY KEY")
	})
	t.Run("mysql", func(t *testing.T) {
		url := os.Getenv("TEST_MYSQL_URL")
		if url == "" {
			t.Skip("TEST_MYSQL_URL not set")
		}
		connection, err := mysql.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		run(t, connection, "BIGINT AUTO_INCREMENT PRIMARY KEY")
	})
}

func TestNestedFExpressionsAndContains(t *testing.T) {
	onBackends(t, []string{"expr_items"}, func(serial string) []string {
		return []string{`CREATE TABLE expr_items (id ` + serial + `, name VARCHAR(40) NOT NULL, stars INTEGER NOT NULL)`}
	}, func(t *testing.T, _ db.DB) {
		ctx := context.Background()
		items := Objects[exprItem]()
		for _, item := range []exprItem{{Name: "a", Stars: 5}, {Name: "b", Stars: 3}, {Name: "c", Stars: 4}} {
			if err := Create(ctx, &item); err != nil {
				t.Fatal(err)
			}
		}
		stars := func() []int {
			t.Helper()
			all, err := items.All(ctx)
			if err != nil {
				t.Fatal(err)
			}
			out := make([]int, len(all))
			for i, item := range all {
				out[i] = item.Stars
			}
			return out
		}
		// (stars + 5) * 2 % 7
		if _, err := items.Update(ctx, "Stars", F("Stars").Add(5).Mul(2).Mod(7)); err != nil {
			t.Fatal(err)
		}
		if got := stars(); got[0] != 6 || got[1] != 2 || got[2] != 4 {
			t.Fatalf("stars = %v", got)
		}
		if _, err := items.Update(ctx, "Stars", F("Stars").Div(4)); err != nil {
			t.Fatal(err)
		}
		// MySQL's "/" is a decimal division, rounded on assignment.
		if got := stars(); !strings.HasSuffix(t.Name(), "mysql") && (got[0] != 1 || got[1] != 0 || got[2] != 1) {
			t.Fatalf("quotients = %v", got)
		}

		first, err := items.Get(ctx, "Name", "a")
		if err != nil {
			t.Fatal(err)
		}
		for name, check := range map[string]struct {
			qs   *QuerySet[exprItem]
			want bool
		}{
			"all":      {items.Filter(), true},
			"filtered": {items.Filter("Name", "b"), false},
			"sliced":   {items.Filter().Offset(1), false},
			"limited":  {items.Filter().Limit(1), true},
		} {
			got, err := check.qs.Contains(ctx, first)
			if err != nil || got != check.want {
				t.Fatalf("%s: Contains = %v, %v", name, got, err)
			}
		}
		if _, err := items.Filter().Contains(ctx, &exprItem{}); err == nil {
			t.Fatal("unsaved instance accepted")
		}
	})
}
