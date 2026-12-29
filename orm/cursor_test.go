package orm

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type cursorItem struct {
	Model
	Name    string    `foundry:"CharField,max_length=100"`
	Score   int64     `foundry:"BigIntegerField"`
	Created time.Time `foundry:"DateTimeField"`
}

func (cursorItem) Meta() Meta { return Meta{TableName: "cursor_items", Ordering: []string{"ID"}} }

func init() { _ = TryRegister[cursorItem]() }

func seedCursorItems(t *testing.T, ctx context.Context) {
	t.Helper()
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	items := []cursorItem{
		{Name: "b", Score: 10, Created: base},
		{Name: "a", Score: 10, Created: base.Add(time.Minute)},
		{Name: "c", Score: 20, Created: base.Add(2 * time.Minute)},
		{Name: "b", Score: 10, Created: base.Add(3 * time.Minute)},
		{Name: "e", Score: 20, Created: base.Add(4 * time.Minute)},
	}
	for i := range items {
		if err := Create(ctx, &items[i]); err != nil {
			t.Fatal(err)
		}
	}
}

func collectCursorPages(t *testing.T, ctx context.Context, qs *QuerySet[cursorItem], limit int) []cursorItem {
	t.Helper()
	var all []cursorItem
	cursor := ""
	for page := 0; page < 20; page++ {
		items, next, err := qs.PageByCursor(ctx, limit, cursor)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		all = append(all, items...)
		if next == "" {
			return all
		}
		if len(items) != limit {
			t.Fatalf("page %d returned %d items with next cursor", page, len(items))
		}
		cursor = next
	}
	t.Fatal("cursor pagination did not terminate")
	return nil
}

func assertCursorOrder(t *testing.T, items []cursorItem) {
	t.Helper()
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	want := []string{"c", "e", "a", "b", "b"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("ordered names = %v, want %v", names, want)
	}
	// Verify the duplicate-name tie was broken by the appended primary key.
	if items[3].ID >= items[4].ID {
		t.Fatalf("tie-break ids = %d, %d", items[3].ID, items[4].ID)
	}
}

func runCursorPaginationTests(t *testing.T, ctx context.Context) {
	t.Helper()
	seedCursorItems(t, ctx)
	ordered := Objects[cursorItem]().OrderBy("-Score", "Name")
	items := collectCursorPages(t, ctx, ordered, 2)
	if len(items) != 5 {
		t.Fatalf("items = %d", len(items))
	}
	assertCursorOrder(t, items)

	// A filter is preserved across pages.
	filtered := Objects[cursorItem]().Filter("Score__gte", 20).OrderBy("-Score", "Name")
	items = collectCursorPages(t, ctx, filtered, 1)
	if len(items) != 2 || items[0].Name != "c" || items[1].Name != "e" {
		t.Fatalf("filtered cursor = %+v", items)
	}

	// Default ordering (primary key) works and returns no cursor on the last page.
	byID := Objects[cursorItem]().OrderBy("ID")
	items = collectCursorPages(t, ctx, byID, 2)
	if len(items) != 5 {
		t.Fatalf("byID items = %d", len(items))
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID >= items[i].ID {
			t.Fatalf("ID order broken: %d >= %d", items[i-1].ID, items[i].ID)
		}
	}

	// Ordering mismatch and invalid cursors are rejected.
	_, first, err := ordered.PageByCursor(ctx, 2, "")
	if err != nil || first == "" {
		t.Fatalf("first cursor = %q, %v", first, err)
	}
	if _, _, err := Objects[cursorItem]().OrderBy("Score").PageByCursor(ctx, 2, first); err == nil {
		t.Fatal("mismatched ordering cursor accepted")
	}
	if _, _, err := ordered.PageByCursor(ctx, 2, "not-a-cursor"); err == nil {
		t.Fatal("invalid cursor accepted")
	}
	if _, _, err := ordered.PageByCursor(ctx, 0, ""); err == nil {
		t.Fatal("zero limit accepted")
	}
	if _, _, err := ordered.Offset(1).PageByCursor(ctx, 2, ""); err == nil {
		t.Fatal("offset cursor accepted")
	}
	if _, _, err := Objects[cursorItem]().Distinct().PageByCursor(ctx, 2, ""); err == nil {
		t.Fatal("distinct cursor accepted")
	}
	if _, _, err := Objects[cursorItem]().OrderBy("-Created").PageByCursor(ctx, 2, ""); err != nil {
		t.Fatalf("time ordering cursor failed: %v", err)
	}
}

func TestPageByCursorSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cursor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE cursor_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		score INTEGER NOT NULL,
		created TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	defer restore()
	runCursorPaginationTests(t, ctx)
}

func TestPageByCursorPostgres(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS cursor_items`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE cursor_items (
		id BIGSERIAL PRIMARY KEY,
		name VARCHAR(100) NOT NULL,
		score BIGINT NOT NULL,
		created TIMESTAMPTZ NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS cursor_items`) })
	runCursorPaginationTests(t, ctx)
}

type cursorNullableItem struct {
	Model
	Name string  `foundry:"CharField,max_length=10"`
	Note *string `foundry:"CharField,max_length=20,null"`
}

func (cursorNullableItem) Meta() Meta { return Meta{TableName: "cursor_nullable_items"} }

func init() { _ = TryRegister[cursorNullableItem]() }

func TestPageByCursorRejectsNullable(t *testing.T) {
	if _, _, err := Objects[cursorNullableItem]().OrderBy("Note").PageByCursor(context.Background(), 2, ""); err == nil {
		t.Fatal("nullable ordering field accepted")
	}
}
