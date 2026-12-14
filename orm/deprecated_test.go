package orm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
)

type deprecatedItem struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (deprecatedItem) Meta() Meta { return Meta{TableName: "deprecated_items"} }

func init() { _ = TryRegister[deprecatedItem]() }

func TestDeprecatedInBulkCompatibility(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "deprecated.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	previous := dbOverride
	dbOverride = connection
	defer func() { dbOverride = previous }()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE deprecated_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 0, 2)
	for _, name := range []string{"one", "two"} {
		item := &deprecatedItem{Name: name}
		if err := Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	packageRows, err := InBulk[deprecatedItem](ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(packageRows) != 2 || packageRows[ids[0]].Name != "one" {
		t.Fatalf("package InBulk = %#v", packageRows)
	}
	queryRows, err := Objects[deprecatedItem]().InBulk(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(queryRows) != 2 || queryRows[ids[1]].Name != "two" {
		t.Fatalf("QuerySet.InBulk = %#v", queryRows)
	}
}

func TestInBulkIsDocumentedAsDeprecated(t *testing.T) {
	data, err := os.ReadFile("helpers.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Count(text, "Deprecated: use InBulkBy or InBulkKeys") < 2 {
		t.Fatal("package and method InBulk must carry Deprecated documentation")
	}
}
