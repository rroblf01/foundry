package query

import (
	"reflect"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
)

type questionDialect struct{}

func (questionDialect) Name() string           { return "sqlite" }
func (questionDialect) Placeholder(int) string { return "?" }
func (questionDialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
func (questionDialect) SupportsReturning() bool  { return true }
func (questionDialect) LikeOperator(bool) string { return "LIKE" }

func int64Ptr(v int64) *int64 { return &v }

func compileWith(t *testing.T, statement Statement) (string, []any) {
	t.Helper()
	sql, args, err := Compile(questionDialect{}, statement)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return sql, args
}

func TestSelect(t *testing.T) {
	statement := &Select{
		Columns: []SelectColumn{
			{Expr: Column{Table: "u", Name: "id"}},
			{Expr: Func{Name: "COUNT", Args: []Expr{Star{}}}, Alias: "total"},
		},
		From: Table{Name: "users", Alias: "u"},
		Joins: []Join{{
			Type:  LeftJoin,
			Table: Table{Name: "posts", Alias: "p"},
			On: Cmp{
				Op:    "=",
				Left:  Column{Table: "p", Name: "user_id"},
				Right: Column{Table: "u", Name: "id"},
			},
		}},
		Where: And{Exprs: []Expr{
			Cmp{Op: "=", Left: Column{Table: "u", Name: "active"}, Right: Value{true}},
			In{
				Expr:   Column{Table: "u", Name: "id"},
				Values: []Expr{Value{1}, Value{2}},
			},
		}},
		GroupBy: []Expr{Column{Table: "u", Name: "id"}},
		Having:  Cmp{Op: ">", Left: Func{Name: "COUNT", Args: []Expr{Star{}}}, Right: Value{1}},
		OrderBy: []Order{{Expr: Column{Table: "u", Name: "id"}, Desc: true}},
		Limit:   int64Ptr(10),
		Offset:  5,
	}

	sql, args := compileWith(t, statement)
	want := `SELECT "u"."id", COUNT(*) AS "total" FROM "users" AS "u" LEFT JOIN "posts" AS "p" ON ("p"."user_id" = "u"."id") WHERE (("u"."active" = ?) AND ("u"."id" IN (?, ?))) GROUP BY "u"."id" HAVING (COUNT(*) > ?) ORDER BY "u"."id" DESC LIMIT 10 OFFSET 5`
	if sql != want {
		t.Fatalf("sql =\n%s\nwant\n%s", sql, want)
	}
	wantArgs := []any{true, 1, 2, 1}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestSelectDistinctWithoutFrom(t *testing.T) {
	sql, args := compileWith(t, &Select{
		Distinct: true,
		Columns:  []SelectColumn{{Expr: Value{1}}},
	})
	if want := "SELECT DISTINCT ?"; sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
	if len(args) != 1 || args[0] != 1 {
		t.Fatalf("args = %#v", args)
	}
}

func TestSelectStar(t *testing.T) {
	sql, _ := compileWith(t, &Select{From: Table{Name: "users"}})
	if want := `SELECT * FROM "users"`; sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
}

func TestInsertRows(t *testing.T) {
	sql, args := compileWith(t, &Insert{
		Table:   Table{Name: "users"},
		Columns: []string{"name", "age"},
		Rows: [][]Expr{
			{Value{"alice"}, Value{30}},
			{Value{"bob"}, Value{31}},
		},
		Returning: []string{"id"},
	})
	want := `INSERT INTO "users" ("name", "age") VALUES (?, ?), (?, ?) RETURNING "id"`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
	if wantArgs := []any{"alice", 30, "bob", 31}; !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %#v", args)
	}
}

func TestInsertDefaultValues(t *testing.T) {
	sql, _ := compileWith(t, &Insert{Table: Table{Name: "counters"}})
	if want := `INSERT INTO "counters" DEFAULT VALUES`; sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
}

func TestUpdate(t *testing.T) {
	sql, args := compileWith(t, &Update{
		Table: Table{Name: "users"},
		Sets: []Assignment{
			{Column: "name", Value: Value{"carol"}},
			{Column: "age", Value: Func{Name: "COALESCE", Args: []Expr{Value{0}, Value{18}}}},
		},
		Where:     Cmp{Op: "=", Left: Column{Name: "id"}, Right: Value{7}},
		Returning: []string{"id", "name"},
	})
	want := `UPDATE "users" SET "name" = ?, "age" = COALESCE(?, ?) WHERE ("id" = ?) RETURNING "id", "name"`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
	if wantArgs := []any{"carol", 0, 18, 7}; !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("args = %#v", args)
	}
}

func TestDelete(t *testing.T) {
	sql, _ := compileWith(t, &Delete{
		Table:     Table{Name: "sessions"},
		Where:     IsNull{Expr: Column{Name: "user_id"}},
		Returning: []string{"id"},
	})
	want := `DELETE FROM "sessions" WHERE ("user_id" IS NULL) RETURNING "id"`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
}

func TestCreateTable(t *testing.T) {
	sql, _ := compileWith(t, &CreateTable{
		Name:        "posts",
		IfNotExists: true,
		Columns: []ColumnDef{
			{Name: "id", Type: "bigserial", PrimaryKey: true},
			{Name: "title", Type: "text", NotNull: true},
			{Name: "published", Type: "boolean", NotNull: true, Default: Raw{SQL: "false"}},
			{Name: "author_id", Type: "bigint", NotNull: true, References: &Reference{
				Table: "users", Column: "id", OnDelete: "CASCADE",
			}},
		},
		Uniques: [][]string{{"title"}},
	})
	want := `CREATE TABLE IF NOT EXISTS "posts" ("id" bigserial PRIMARY KEY, "title" text NOT NULL, "published" boolean NOT NULL DEFAULT false, "author_id" bigint NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE, UNIQUE ("title"))`
	if sql != want {
		t.Fatalf("sql =\n%s\nwant\n%s", sql, want)
	}
}

func TestCreateIndex(t *testing.T) {
	sql, _ := compileWith(t, &CreateIndex{
		Name:    "posts_slug_published_idx",
		Table:   "posts",
		Columns: []string{"slug", "published"},
		Unique:  true,
	})
	want := `CREATE UNIQUE INDEX "posts_slug_published_idx" ON "posts" ("slug", "published")`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
}

func TestIdentifierQuoting(t *testing.T) {
	sql, _ := compileWith(t, &Select{
		Columns: []SelectColumn{{Expr: Column{Table: `us"ers`, Name: `we"ird`}}},
	})
	want := `SELECT "us""ers"."we""ird"`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
}

func TestCompileErrors(t *testing.T) {
	cases := []Statement{
		&Update{Table: Table{Name: "t"}},
		&Insert{Table: Table{Name: "t"}, Columns: []string{"a"}, Rows: [][]Expr{{}}},
		&CreateTable{Name: "t"},
		&CreateTable{Name: "t", Columns: []ColumnDef{{Name: "a"}}},
		&CreateIndex{Name: "i", Table: "t"},
	}
	for _, statement := range cases {
		if _, _, err := Compile(questionDialect{}, statement); err == nil {
			t.Errorf("Compile(%T) succeeded, want error", statement)
		}
	}
}

func TestCompileUnsupportedStatement(t *testing.T) {
	if _, _, err := Compile(questionDialect{}, unexpectedStatement{}); err == nil {
		t.Fatal("Compile accepted an unknown statement")
	}
}

type unexpectedStatement struct{}

func (unexpectedStatement) statementNode() {}

func TestCompileNoReturningDialect(t *testing.T) {
	if _, _, err := Compile(noReturningDialect{}, &Insert{
		Table:     Table{Name: "t"},
		Columns:   []string{"a"},
		Rows:      [][]Expr{{Value{1}}},
		Returning: []string{"id"},
	}); err == nil {
		t.Fatal("Compile ignored the dialect's lack of RETURNING support")
	}
}

type noReturningDialect struct{ questionDialect }

func (noReturningDialect) SupportsReturning() bool  { return false }
func (noReturningDialect) LikeOperator(bool) string { return "LIKE" }

var _ db.Dialect = questionDialect{}

type postgresDialect struct{ questionDialect }

func (postgresDialect) Name() string { return "postgres" }

func TestSelectForUpdate(t *testing.T) {
	statement := &Select{From: Table{Name: "users"}, ForUpdate: true}
	sql, _, err := Compile(postgresDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	if sql != `SELECT * FROM "users" FOR UPDATE` {
		t.Fatalf("sql = %q", sql)
	}
	statement.ForUpdateNoWait = true
	sql, _, _ = Compile(postgresDialect{}, statement)
	if !strings.HasSuffix(sql, " FOR UPDATE NOWAIT") {
		t.Fatalf("nowait sql = %q", sql)
	}
	statement.ForUpdateNoWait = false
	statement.ForUpdateSkip = true
	sql, _, _ = Compile(postgresDialect{}, statement)
	if !strings.HasSuffix(sql, " FOR UPDATE SKIP LOCKED") {
		t.Fatalf("skip locked sql = %q", sql)
	}
	sql, _, _ = Compile(questionDialect{}, statement)
	if strings.Contains(sql, "FOR UPDATE") {
		t.Fatalf("sqlite sql = %q", sql)
	}
}

func TestSelectCTEAndDerivedTable(t *testing.T) {
	statement := &Select{
		CTEs: []CTE{{
			Name:    "adults",
			Columns: []string{"id", "name"},
			Query: &Select{
				Columns: []SelectColumn{
					{Expr: Column{Name: "id"}},
					{Expr: Column{Name: "name"}},
				},
				From:  Table{Name: "users"},
				Where: Cmp{Op: ">", Left: Column{Name: "age"}, Right: Value{40}},
			},
		}},
		Columns: []SelectColumn{{Expr: Column{Table: "a", Name: "name"}}},
		From:    Table{Name: "adults", Alias: "a"},
	}
	sql, _ := compileWith(t, statement)
	want := `WITH "adults" ("id", "name") AS (SELECT "id", "name" FROM "users" WHERE ("age" > ?)) SELECT "a"."name" FROM "adults" AS "a"`
	if sql != want {
		t.Fatalf("cte sql =\n%s\nwant\n%s", sql, want)
	}

	derived := &Select{
		Columns: []SelectColumn{{Expr: Column{Table: "x", Name: "name"}}},
		From: Table{
			Alias: "x",
			Query: &Select{
				Columns: []SelectColumn{{Expr: Column{Name: "name"}}},
				From:    Table{Name: "users"},
			},
		},
	}
	sql, _ = compileWith(t, derived)
	want = `SELECT "x"."name" FROM (SELECT "name" FROM "users") AS "x"`
	if sql != want {
		t.Fatalf("derived sql =\n%s\nwant\n%s", sql, want)
	}
}

func TestCreateTrigramIndex(t *testing.T) {
	statement := &CreateIndex{
		Name:      "docs_title_trgm",
		Table:     "docs",
		Columns:   []string{"title"},
		Using:     "gin",
		OpClasses: []string{"gin_trgm_ops"},
	}
	sql, _ := compileWith(t, statement)
	want := `CREATE INDEX "docs_title_trgm" ON "docs" USING gin ("title" gin_trgm_ops)`
	if sql != want {
		t.Fatalf("sql = %q, want %q", sql, want)
	}
	bad := &CreateIndex{Name: "x", Table: "docs", Columns: []string{"title"}, Using: "evil; DROP"}
	if _, _, err := Compile(questionDialect{}, bad); err == nil {
		t.Fatal("invalid index method was accepted")
	}
}

func TestSelectRecursiveCTEUnion(t *testing.T) {
	statement := &Select{
		WithRecursive: true,
		CTEs: []CTE{{
			Name:    "nums",
			Columns: []string{"n"},
			Query: &Select{
				Columns: []SelectColumn{{Expr: Value{1}}},
				Union: &Select{
					Columns: []SelectColumn{{Expr: Bin{
						Op:    "+",
						Left:  Column{Name: "n"},
						Right: Value{1},
					}}},
					From:  Table{Name: "nums"},
					Where: Cmp{Op: "<", Left: Column{Name: "n"}, Right: Value{5}},
				},
				UnionAll: true,
			},
		}},
		Columns: []SelectColumn{{Expr: Column{Name: "n"}}},
		From:    Table{Name: "nums"},
	}
	sql, _ := compileWith(t, statement)
	want := `WITH RECURSIVE "nums" ("n") AS (SELECT ? UNION ALL SELECT ("n" + ?) FROM "nums" WHERE ("n" < ?)) SELECT "n" FROM "nums"`
	if sql != want {
		t.Fatalf("recursive cte sql =\n%s\nwant\n%s", sql, want)
	}
	if strings.Contains(sql, "UNION ALL UNION") {
		t.Fatalf("duplicated union: %s", sql)
	}
}

func TestSelectSetOps(t *testing.T) {
	operand := &Select{
		Columns: []SelectColumn{{Expr: Column{Name: "id"}}},
		From:    Table{Name: "users"},
		Where:   Cmp{Op: ">", Left: Column{Name: "score"}, Right: Value{5}},
	}
	statement := &Select{
		Columns: []SelectColumn{{Expr: Column{Name: "id"}}},
		From:    Table{Name: "users"},
		Where:   Cmp{Op: ">", Left: Column{Name: "score"}, Right: Value{1}},
		OrderBy: []Order{{Expr: Column{Name: "id"}}},
		Limit:   int64Ptr(5),
		SetOps:  []SetOp{{Kind: SetIntersection, Query: operand}},
	}
	sql, _, _ := Compile(postgresDialect{}, statement)
	want := `(SELECT "id" FROM "users" WHERE ("score" > ?)) INTERSECT (SELECT "id" FROM "users" WHERE ("score" > ?)) ORDER BY "id" ASC LIMIT 5`
	if sql != want {
		t.Fatalf("set op sql =\n%s\nwant\n%s", sql, want)
	}
}

func TestSelectForUpdateOf(t *testing.T) {
	statement := &Select{
		From:        Table{Name: "users"},
		ForUpdate:   true,
		ForUpdateOf: []string{"users", "posts"},
	}
	sql, _, err := Compile(postgresDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	if sql != `SELECT * FROM "users" FOR UPDATE OF "users", "posts"` {
		t.Fatalf("sql = %q", sql)
	}
}

type mysqlTestDialect struct{ questionDialect }

func (mysqlTestDialect) Name() string { return "mysql" }
func (mysqlTestDialect) QuoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func TestCreateTableMySQLForeignKey(t *testing.T) {
	sql, _, err := Compile(mysqlTestDialect{}, &CreateTable{
		Name: "memberships",
		Columns: []ColumnDef{
			{Name: "post_id", Type: "BIGINT", NotNull: true, References: &Reference{
				Table: "posts", Column: "id", OnDelete: "CASCADE",
			}},
			{Name: "tag_id", Type: "BIGINT", NotNull: true, References: &Reference{
				Table: "tags", Column: "id", OnDelete: "SET NULL",
			}},
		},
		Uniques: [][]string{{"post_id", "tag_id"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `memberships` (`post_id` BIGINT NOT NULL, `tag_id` BIGINT NOT NULL, UNIQUE KEY `memberships_post_id_tag_id_key` (`post_id`, `tag_id`), CONSTRAINT `memberships_post_id_fkey` FOREIGN KEY (`post_id`) REFERENCES `posts` (`id`) ON DELETE CASCADE, CONSTRAINT `memberships_tag_id_fkey` FOREIGN KEY (`tag_id`) REFERENCES `tags` (`id`) ON DELETE SET NULL)"
	if sql != want {
		t.Fatalf("sql =\n%s\nwant\n%s", sql, want)
	}
}
