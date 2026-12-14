package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestTestCommand(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	command, ok := Lookup("test")
	if !ok {
		t.Fatal("test command is not registered")
	}
	var out bytes.Buffer
	env := &Env{Settings: &conf.Settings{}, Out: &out, Err: &out}
	if err := command.Run(context.Background(), env, []string{"-run", "TestThing", "./pkg"}); err != nil {
		t.Fatalf("test: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := "test\n-run\nTestThing\n./pkg\n"
	if string(data) != want {
		t.Fatalf("args = %q, want %q", data, want)
	}
}
