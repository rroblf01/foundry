package sessions

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestDBStoreOnEveryBackend(t *testing.T) {
	ctx := context.Background()
	backends := map[string]func(t *testing.T) (db.DB, error){
		"sqlite": func(t *testing.T) (db.DB, error) { return sqlite.Open(filepath.Join(t.TempDir(), "sessions.db")) },
	}
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		backends["postgres"] = func(*testing.T) (db.DB, error) { return postgres.OpenDSN(ctx, dsn) }
	}
	if dsn := os.Getenv("TEST_MYSQL_URL"); dsn != "" {
		backends["mysql"] = func(*testing.T) (db.DB, error) { return mysql.OpenDSN(ctx, dsn) }
	}
	for name, open := range backends {
		t.Run(name, func(t *testing.T) {
			connection, err := open(t)
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS foundry_session")
			store, err := NewDBStore(ctx, connection)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{"first", "second"} {
				if err := store.Save(ctx, "key", map[string]any{"v": value}); err != nil {
					t.Fatal(err)
				}
				got, found, err := store.Load(ctx, "key")
				if err != nil || !found || got["v"] != value {
					t.Fatalf("Load = %v %v %v", got, found, err)
				}
			}
			if n, err := store.DeleteExpired(ctx); err != nil || n != 0 {
				t.Fatalf("DeleteExpired of a live session = %d, %v", n, err)
			}
			store.MaxAge = -time.Hour
			if err := store.Save(ctx, "old", map[string]any{}); err != nil {
				t.Fatal(err)
			}
			if n, err := store.DeleteExpired(ctx); err != nil || n != 1 {
				t.Fatalf("DeleteExpired = %d, %v", n, err)
			}
		})
	}
}
