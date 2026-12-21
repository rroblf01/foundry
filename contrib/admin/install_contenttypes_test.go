package admin

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/contenttypes"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestInstallCreatesContentTypesTable(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "admin-install.db"))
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
	if _, err := contenttypes.Get(ctx, "admin", "logentry"); err != nil {
		t.Fatalf("content type after admin.Install: %v", err)
	}
	// Install is idempotent.
	if err := Install(ctx, connection); err != nil {
		t.Fatalf("second admin.Install: %v", err)
	}
}
