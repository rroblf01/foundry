package orm

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/query"
)

type regMTIParent struct {
	Model
	Name string `foundry:"CharField,max_length=50"`
}

func (regMTIParent) Meta() Meta { return Meta{TableName: "reg_mti_parents"} }

type regMTIChild struct {
	regMTIParent
	Tick time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (regMTIChild) Meta() Meta { return Meta{TableName: "reg_mti_children"} }

func init() {
	_ = TryRegister[regMTIParent]()
	_ = TryRegister[regMTIChild]()
}

func TestMTIAutoTimestampInserted(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "mti_auto.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE reg_mti_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE reg_mti_children (reg_mti_parent_ptr_id INTEGER PRIMARY KEY, tick TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	child := &regMTIChild{}
	child.Name = "child"
	if err := Create(ctx, child); err != nil {
		t.Fatal(err)
	}
	if child.Tick.IsZero() {
		t.Fatal("in-memory auto_now_add timestamp was not populated")
	}
	rows, err := connection.Query(ctx, `SELECT tick FROM reg_mti_children WHERE reg_mti_parent_ptr_id = ?`, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("child row missing")
	}
	var stored any
	if err := rows.Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored == "" {
		t.Fatalf("auto_now_add column stored as %#v", stored)
	}
}

func TestSQLiteThreeValuedNullFilteringAndCountFilter(t *testing.T) {
	sqliteFixture(t)
	ctx := context.Background()
	age := 30
	alice := &sqAuthor{Name: "Alice", Age: &age}
	bob := &sqAuthor{Name: "Bob"}
	if err := Create(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, bob); err != nil {
		t.Fatal(err)
	}
	// The engine follows SQL three-valued logic for a plain NOT...
	var matched int
	connection, err := database(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := connection.Query(ctx, `SELECT name FROM `+Objects[sqAuthor]().meta.Table+` WHERE NOT (age = 25)`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		matched++
	}
	rows.Close()
	if matched != 1 {
		t.Fatalf("NOT over a NULL row matched %d rows", matched)
	}
	// ...while Exclude keeps the NULL row, like Django.
	excluded, err := Objects[sqAuthor]().Exclude("Age", 25).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(excluded) != 2 {
		t.Fatalf("Exclude with NULL row = %+v", excluded)
	}

	setDB(t)
	result, err := Objects[setItem]().Aggregate(ctx, CountAgg("").Where(Q("Score__gte", 3)).As("filtered"))
	if err != nil {
		t.Fatal(err)
	}
	if result["filtered"] != int64(3) {
		t.Fatalf("filtered COUNT(*) = %#v", result["filtered"])
	}
}

func TestSQLiteSetOperationsApplyOrderAndLimitToCombinedResult(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	items, err := Objects[setItem]().Filter("Score__lte", 3).
		Union(Objects[setItem]().Filter("Score", 5), false).
		OrderBy("-Score").Limit(2).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Score != 5 || items[1].Score != 3 {
		t.Fatalf("ordered limited union = %+v", items)
	}
	limited, err := Objects[setItem]().Filter("Score__lte", 2).Limit(2).
		Union(Objects[setItem]().Filter("Score", 5), true).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 2 {
		t.Fatalf("union limit returned %d rows", len(limited))
	}
}

func TestCompositeRelationNestedLookupRejected(t *testing.T) {
	openCompositeFKDB(t)
	ctx := context.Background()
	tenant := &cfkTenant{Tenant: "acme", Code: "a1", Name: "Acme"}
	if err := Create(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	child := &cfkChild{Name: "child"}
	if err := child.Ref.Set(tenant); err != nil {
		t.Fatal(err)
	}
	if err := child.Owner.Set(tenant); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, child); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[cfkChild]().Filter("Ref__Name", "Acme").All(ctx); err == nil ||
		!strings.Contains(err.Error(), "composite relation") {
		t.Fatalf("composite nested lookup error = %v", err)
	}
}

type mysqlWriteDialect struct{}

func (mysqlWriteDialect) Name() string             { return "mysql" }
func (mysqlWriteDialect) Placeholder(int) string   { return "?" }
func (mysqlWriteDialect) SupportsReturning() bool  { return false }
func (mysqlWriteDialect) LikeOperator(bool) string { return "LIKE" }
func (mysqlWriteDialect) QuoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

type mysqlWriteDB struct{ *fakeDB }

func (mysqlWriteDB) Dialect() db.Dialect { return mysqlWriteDialect{} }

func TestMySQLJoinedWriteUsesDerivedTable(t *testing.T) {
	qs := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland")
	connection := mysqlWriteDB{&fakeDB{}}
	condition, err := qs.writeCondition(context.Background(), connection)
	if err != nil {
		t.Fatal(err)
	}
	sql, _, err := query.Compile(mysqlWriteDialect{}, &query.Update{
		Table: query.Table{Name: "join_people"},
		Sets:  []query.Assignment{{Column: "name", Value: query.Value{V: "Renamed"}}},
		Where: condition,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "FROM (SELECT") {
		t.Fatalf("mysql joined update did not wrap subquery in derived table:\n%s", sql)
	}
}
