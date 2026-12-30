package admin

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/migrations"
)

// A new project only runs "migrate": the admin index needs the history table.
func TestMigrateCreatesTheHistoryTable(t *testing.T) {
	ctx := context.Background()
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for run := 0; run < 2; run++ {
		if _, err := migrations.Apply(ctx, database, nil); err != nil {
			t.Fatalf("migrate %d: %v", run, err)
		}
	}
	rows, err := database.Query(ctx, "SELECT snapshot FROM admin_log_entry")
	if err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
}
