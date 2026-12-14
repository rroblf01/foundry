package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
)

func TestSQLSequenceResetSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "sequence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	var out bytes.Buffer
	env := &Env{Out: &out}
	if err := runSQLSequenceReset(context.Background(), env, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "only supported on PostgreSQL") {
		t.Fatalf("output = %q", out.String())
	}
}
