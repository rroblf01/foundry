package auth

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestCreateSuperuserNoInput(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "noinput.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	defer orm.SetDatabase(connection)()
	ctx := context.Background()
	var out bytes.Buffer
	env := &cli.Env{Out: &out, Err: &out}
	t.Setenv("FOUNDRY_SUPERUSER_USERNAME", "")
	t.Setenv("FOUNDRY_SUPERUSER_PASSWORD", "")
	if err := runCreateSuperuser(ctx, env, []string{"--noinput"}); err == nil {
		t.Fatal("missing values accepted")
	}
	t.Setenv("FOUNDRY_SUPERUSER_USERNAME", "deploy")
	t.Setenv("FOUNDRY_SUPERUSER_PASSWORD", "from-the-environment")
	if err := runCreateSuperuser(ctx, env, []string{"--noinput"}); err != nil {
		t.Fatal(err)
	}
	user, err := findUserByUsername(ctx, "deploy")
	if err != nil || user == nil || !user.IsSuperuser || !user.CheckPassword("from-the-environment") {
		t.Fatalf("user = %+v, %v", user, err)
	}
}
