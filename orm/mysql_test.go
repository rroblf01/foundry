package orm

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

type mysqlItem struct {
	Model
	Name    string    `foundry:"CharField,max_length=100"`
	Active  bool      `foundry:"BooleanField,default=false"`
	Score   int       `foundry:"IntegerField,default=0"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (mysqlItem) Meta() Meta { return Meta{TableName: "orm_mysql_items", Ordering: []string{"ID"}} }

func init() { _ = TryRegister[mysqlItem]() }

func TestORMWithMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL ORM tests")
	}
	ctx := context.Background()
	pool, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := SetDatabase(pool)
	defer restore()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS orm_mysql_items`,
		`CREATE TABLE orm_mysql_items (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(100) NOT NULL, active TINYINT(1) NOT NULL DEFAULT 0, score BIGINT NOT NULL DEFAULT 0, created DATETIME(6) NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	first := &mysqlItem{Name: "first", Active: true, Score: 3}
	if err := Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if first.ID == 0 {
		t.Fatal("id was not assigned")
	}
	if err := Create(ctx, &mysqlItem{Name: "second", Active: false, Score: 5}); err != nil {
		t.Fatal(err)
	}
	items, err := Objects[mysqlItem]().Filter("Active", true).OrderBy("-Score").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "first" || !items[0].Active {
		t.Fatalf("items = %+v", items)
	}
	got, err := Objects[mysqlItem]().Get(ctx, "ID", first.ID)
	if err != nil || got.Name != "first" || got.Score != 3 || !got.Active {
		t.Fatalf("got = %+v, %v", got, err)
	}
	if _, err := Objects[mysqlItem]().Filter("ID", first.ID).Update(ctx, "Score", 9); err != nil {
		t.Fatal(err)
	}
	got, _ = Objects[mysqlItem]().Get(ctx, "ID", first.ID)
	if got.Score != 9 {
		t.Fatalf("updated score = %d", got.Score)
	}
	count, err := Objects[mysqlItem]().Count(ctx)
	if err != nil || count != 2 {
		t.Fatalf("count = %d, %v", count, err)
	}
	union, err := Objects[mysqlItem]().Filter("Name", "first").Union(Objects[mysqlItem]().Filter("Name", "second"), false).All(ctx)
	if err != nil || len(union) != 2 {
		t.Fatalf("union = %+v, %v", union, err)
	}
	intersection, err := Objects[mysqlItem]().Filter("Score__gte", 4).Intersection(Objects[mysqlItem]().Filter("Score__lte", 9), false).All(ctx)
	if err != nil || len(intersection) != 2 {
		t.Fatalf("intersection = %+v, %v", intersection, err)
	}
	difference, err := Objects[mysqlItem]().Filter("Score__gte", 5).Difference(Objects[mysqlItem]().Filter("Score__lte", 5), false).All(ctx)
	if err != nil || len(difference) != 1 || difference[0].Name != "first" {
		t.Fatalf("difference = %+v, %v", difference, err)
	}
	if lines, err := Objects[mysqlItem]().Filter("Score__gte", 4).Explain(ctx, false); err != nil || len(lines) == 0 {
		t.Fatalf("explain = %v, %v", lines, err)
	}
	if err := Delete(ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[mysqlItem]().Get(ctx, "ID", first.ID); err == nil {
		t.Fatal("deleted object still exists")
	}
	// Ensure the engine can be selected through settings.
	if _, err := mysql.OpenDSN(ctx, "mysql://user:pass@127.0.0.1:1/db"); err == nil {
		t.Fatal("unreachable server accepted")
	}
}
