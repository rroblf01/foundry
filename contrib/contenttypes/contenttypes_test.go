package contenttypes

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type ctNote struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
}

func (ctNote) Meta() orm.Meta { return orm.Meta{TableName: "ct_notes", AppLabel: "cttests"} }

func init() { _ = orm.TryRegister[ctNote]() }

func TestInstallSyncAndLookup(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "contenttypes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := Sync(ctx, connection); err != nil {
		t.Fatal(err)
	}
	// Idempotent.
	if err := Sync(ctx, connection); err != nil {
		t.Fatal(err)
	}
	contentType, err := Get(ctx, "cttests", "ctnote")
	if err != nil {
		t.Fatal(err)
	}
	if contentType.ModelName != "ctnote" {
		t.Fatalf("content type = %+v", contentType)
	}
	byModel, err := ForModel[ctNote](ctx)
	if err != nil || byModel.ID != contentType.ID {
		t.Fatalf("for model = %+v, %v", byModel, err)
	}
	if _, err := Get(ctx, "missing", "model"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing = %v", err)
	}
}
