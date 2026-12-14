package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestInspectDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inspect.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE users (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		age INTEGER,
		active BOOLEAN NOT NULL DEFAULT 1,
		created DATETIME NOT NULL,
		nickname VARCHAR(50)
	)`); err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	defer restore()
	command, ok := Lookup("inspectdb")
	if !ok {
		t.Fatal("inspectdb is not registered")
	}
	var out bytes.Buffer
	env := &Env{Settings: &conf.Settings{}, Out: &out, Err: &out}
	if err := command.Run(ctx, env, nil); err != nil {
		t.Fatalf("inspectdb: %v\n%s", err, out.String())
	}
	text := out.String()
	for _, want := range []string{
		"type Users struct",
		"Name string `foundry:\"TextField\"`",
		"Age int64 `foundry:\"IntegerField,null\"`",
		"Active bool `foundry:\"BooleanField\"`",
		"Created time.Time `foundry:\"DateTimeField\"`",
		"Nickname string `foundry:\"CharField,max_length=50,null\"`",
		`TableName: "users"`,
		`"time"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Id int64") {
		t.Error("integer primary key was generated")
	}
	out.Reset()
	if err := command.Run(ctx, env, []string{"--table=missing"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "type Users struct") {
		t.Error("--table filter did not apply")
	}
}

func TestDBShell(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sqlite3"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	command, ok := Lookup("dbshell")
	if !ok {
		t.Fatal("dbshell is not registered")
	}
	settings := &conf.Settings{Databases: map[string]conf.Database{
		"default": {Engine: conf.EngineSQLite, Path: "/tmp/example.db"},
	}}
	var out bytes.Buffer
	if err := command.Run(context.Background(), &Env{Settings: settings, Out: &out, Err: &out}, nil); err != nil {
		t.Fatalf("dbshell: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "/tmp/example.db" {
		t.Fatalf("args = %q", data)
	}
}
