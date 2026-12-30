package redirects

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestMigrateCreatesRedirectTable(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "redirects.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	t.Cleanup(orm.SetDatabase(connection))
	ctx := context.Background()
	for range 2 {
		if _, err := migrations.Apply(ctx, connection, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := orm.Create(ctx, &Redirect{OldPath: "/old/", NewPath: "/new/"}); err != nil {
		t.Fatal(err)
	}
}
