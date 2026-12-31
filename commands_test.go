package foundry_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
)

func TestRegisterCommand(t *testing.T) {
	foundry.RegisterCommand(foundry.Command{
		Name:    "greet-test",
		Usage:   "greet-test name",
		Summary: "Say hello.",
		Run: func(_ context.Context, env *foundry.CommandEnv, args []string) error {
			fmt.Fprintf(env.Out, "hello %s", strings.Join(args, " "))
			return nil
		},
	})
	var out, errOut bytes.Buffer
	settings := foundry.Settings{SecretKey: "test-secret-key", Debug: true, Databases: map[string]foundry.Database{
		"default": {Engine: foundry.EngineSQLite, Path: ":memory:"},
	}}
	code := foundry.Main(context.Background(), settings, []string{"greet-test", "Ada"}, foundry.IO{Out: &out, Err: &errOut})
	if code != 0 || out.String() != "hello Ada" {
		t.Fatalf("code = %d, out = %q, err = %q", code, out.String(), errOut.String())
	}
}
