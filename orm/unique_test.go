package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/errs"
)

type uniqueItem struct {
	Model
	Code     string  `foundry:"CharField,max_length=50,unique"`
	Alias    *string `foundry:"CharField,max_length=50,unique,null"`
	Category string  `foundry:"CharField,max_length=20"`
	Kind     string  `foundry:"CharField,max_length=20"`
}

func (uniqueItem) Meta() Meta {
	return Meta{
		TableName:      "unique_items",
		UniqueTogether: [][]string{{"Category", "Kind"}},
	}
}

func init() {
	_ = TryRegister[uniqueItem]()
}

func uniqueDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unique.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE unique_items (
		id INTEGER PRIMARY KEY,
		code TEXT NOT NULL,
		alias TEXT,
		category TEXT NOT NULL,
		kind TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
}

func TestUniqueFields(t *testing.T) {
	uniqueDB(t)
	ctx := context.Background()

	first := uniqueItem{Code: "a", Category: "g", Kind: "k"}
	if err := Create(ctx, &first); err != nil {
		t.Fatalf("create: %v", err)
	}
	duplicateCode := uniqueItem{Code: "a", Category: "other", Kind: "other"}
	if err := Create(ctx, &duplicateCode); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate code error = %v", err)
	}

	// The unique_together pair is also enforced.
	duplicatePair := uniqueItem{Code: "b", Category: "g", Kind: "k"}
	if err := Create(ctx, &duplicatePair); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate pair error = %v", err)
	}
	differentKind := uniqueItem{Code: "b", Category: "g", Kind: "j"}
	if err := Create(ctx, &differentKind); err != nil {
		t.Fatalf("different pair: %v", err)
	}

	// Updating an existing row without changing its unique values is allowed.
	first.Kind = "j2"
	first.Category = "g2"
	if err := Save(ctx, &first); err != nil {
		t.Fatalf("self update: %v", err)
	}

	// Updating to another row's code fails.
	first.Code = "b"
	if err := Save(ctx, &first); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate update error = %v", err)
	}

	// NULL unique values do not collide.
	nullA := uniqueItem{Code: "c", Category: "c1", Kind: "ck"}
	nullB := uniqueItem{Code: "d", Category: "c2", Kind: "ck"}
	if err := Create(ctx, &nullA); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &nullB); err != nil {
		t.Fatal(err)
	}
	alias := "shared"
	nullA.Alias = &alias
	if err := Save(ctx, &nullA); err != nil {
		t.Fatalf("first alias: %v", err)
	}
	nullB.Alias = &alias
	if err := Save(ctx, &nullB); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate alias error = %v", err)
	}
}

func TestUniqueBulkCreate(t *testing.T) {
	uniqueDB(t)
	ctx := context.Background()

	models := []uniqueItem{
		{Code: "a", Category: "g", Kind: "k"},
		{Code: "a", Category: "g2", Kind: "k2"},
	}
	if err := BulkCreate(ctx, models); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("batch duplicate code error = %v", err)
	}

	models = []uniqueItem{
		{Code: "x", Category: "g", Kind: "k"},
		{Code: "y", Category: "g", Kind: "k"},
	}
	if err := BulkCreate(ctx, models); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("batch duplicate pair error = %v", err)
	}
}
