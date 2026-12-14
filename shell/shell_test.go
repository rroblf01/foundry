package shell

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
)

type ShellItem struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (ShellItem) Meta() orm.Meta { return orm.Meta{TableName: "shell_items"} }

var shellDB *sqlite.DB
var shellCtx = context.Background()

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "foundry-shell")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	connection, err := sqlite.Open(filepath.Join(dir, "shell.db"))
	if err != nil {
		panic(err)
	}
	shellDB = connection
	restore := orm.SetDatabase(connection)
	if _, err := connection.Exec(shellCtx,
		`CREATE TABLE shell_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL)`); err != nil {
		panic(err)
	}
	if err := orm.TryRegister[ShellItem](); err != nil {
		panic(err)
	}
	code := m.Run()
	restore()
	connection.Close()
	os.Exit(code)
}

func newTestShell(t *testing.T) (*Shell, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	instance := New(Options{Out: &out, Err: &errOut})
	return instance, &out, &errOut
}

func TestExpressionsAndVariables(t *testing.T) {
	instance, out, _ := newTestShell(t)
	cases := []struct {
		line string
		want string
	}{
		{"1 + 2*3", "7\n"},
		{`"a" + "b"`, "\"ab\"\n"},
		{"2 < 3", "true\n"},
		{"!(1 == 2)", "true\n"},
		{"len([]any{1, 2, 3})", "3\n"},
		{"int64(7) / 2", "3\n"},
	}
	for _, tt := range cases {
		out.Reset()
		if err := instance.Run(tt.line); err != nil {
			t.Fatalf("%s: %v", tt.line, err)
		}
		if out.String() != tt.want {
			t.Errorf("%s = %q, want %q", tt.line, out.String(), tt.want)
		}
	}

	out.Reset()
	if err := instance.Run("x := 10"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("x + 5"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "15\n" {
		t.Errorf("variables = %q", out.String())
	}
	if err := instance.Run("y = 1"); err == nil {
		t.Error("assignment to an undefined variable succeeded")
	}
	if err := instance.Run("x = 20"); err != nil {
		t.Fatal(err)
	}
}

func TestErrors(t *testing.T) {
	instance, _, errOut := newTestShell(t)
	for _, line := range []string{"missing", "1 / 0", "unknown(1)", "ShellItem.Nope()"} {
		if err := instance.Run(line); err == nil {
			t.Errorf("%q succeeded", line)
		}
		if !strings.Contains(errOut.String(), "error:") {
			t.Errorf("%q did not report an error", line)
		}
		errOut.Reset()
	}
}

func TestModelQueries(t *testing.T) {
	ctx := context.Background()
	if _, err := orm.Objects[ShellItem]().Filter("ID__gte", 0).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	alpha := ShellItem{Name: "Alpha"}
	beta := ShellItem{Name: "Beta"}
	for _, item := range []*ShellItem{&alpha, &beta} {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}

	instance, out, errOut := newTestShell(t)
	run := func(line string) string {
		t.Helper()
		out.Reset()
		errOut.Reset()
		if err := instance.Run(line); err != nil {
			t.Fatalf("%s: %v (%s)", line, err, errOut.String())
		}
		return out.String()
	}

	if got := run("ShellItem.Objects.Count()"); got != "2\n" {
		t.Fatalf("count = %q", got)
	}
	all := run(`ShellItem.Objects.Filter("Name", "Alpha").All()`)
	if !strings.Contains(all, "Alpha") || strings.Contains(all, "Beta") {
		t.Errorf("filter = %q", all)
	}
	if first := run(`ShellItem.Objects.OrderBy("Name").First()`); !strings.Contains(first, "Alpha") {
		t.Errorf("first = %q", first)
	}
	if got := run(`ShellItem.Objects.Get(1)`); !strings.Contains(got, "Alpha") {
		t.Errorf("get = %q", got)
	}
	created := run(`ShellItem.Objects.Create(map[string]any{"Name": "Gamma"})`)
	if !strings.Contains(created, "Gamma") {
		t.Errorf("create = %q", created)
	}
	if got := run("ShellItem.Objects.Count()"); got != "3\n" {
		t.Errorf("count after create = %q", got)
	}
	if got := run("ShellItem.Objects.Exists()"); got != "true\n" {
		t.Errorf("exists = %q", got)
	}
	if got := run("len(ShellItem.Objects.All())"); got != "3\n" {
		t.Errorf("len= %q", got)
	}
}

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	instance := New(Options{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, HistoryPath: path})
	if err := instance.Run("1 + 1"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("2 + 2"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "1 + 1") || !strings.Contains(string(data), "2 + 2") {
		t.Errorf("history = %q", data)
	}

	reloaded := New(Options{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, HistoryPath: path})
	copy := reloaded.historyEntries()
	if len(copy) != 2 {
		t.Errorf("reloaded history = %v", copy)
	}
}

func TestLoop(t *testing.T) {
	var out, errOut bytes.Buffer
	instance := New(Options{In: strings.NewReader("1 + 1\nexit\n"), Out: &out, Err: &errOut})
	if err := instance.Loop("banner"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "banner") || !strings.Contains(out.String(), "2") {
		t.Errorf("loop output = %q", out.String())
	}
	if !strings.Contains(out.String(), ">>> ") {
		t.Error("loop did not print a prompt")
	}
}

func TestMultipleAssignment(t *testing.T) {
	instance, out, _ := newTestShell(t)
	if err := instance.Run("a, b := 1, 2"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("a + b"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "3") {
		t.Fatalf("output = %q", got)
	}
	out.Reset()
	if err := instance.Run("a, b = 10, 20"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("a * b"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "200") {
		t.Fatalf("output = %q", got)
	}
	if err := instance.Run("x, y := 1, 2, 3"); err == nil {
		t.Fatal("mismatched assignment accepted")
	}
	if err := instance.Run("newvar, _ := 5, 6"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("newvar"); err != nil {
		t.Fatal(err)
	}
}

type shellMulti struct{}

func (shellMulti) Pair() (int, int)        { return 7, 9 }
func (shellMulti) WithError() (int, error) { return 11, nil }
func (shellMulti) Failing() (int, error)   { return 0, os.ErrPermission }

func TestMultipleReturnAssignments(t *testing.T) {
	instance, out, _ := newTestShell(t)
	instance.symbols["multi"] = shellMulti{}
	if err := instance.Run("a, b := multi.Pair()"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := instance.Run("a + b"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "16\n" {
		t.Fatalf("a+b = %q", got)
	}
	out.Reset()
	if err := instance.Run("a, b = multi.Pair()"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("c := multi.WithError()"); err != nil {
		t.Fatal(err)
	}
	if err := instance.Run("c"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "11") {
		t.Fatalf("output = %q", got)
	}
	if err := instance.Run("x, y := multi.WithError()"); err == nil {
		t.Fatal("assigning a single value to two targets succeeded")
	}
	if err := instance.Run("_, _ := multi.Failing()"); err == nil {
		t.Fatal("a non-nil error was ignored")
	}
}

func TestEvaluationLimits(t *testing.T) {
	instance := New(Options{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, MaxSteps: 5})
	if err := instance.Run("1 + 2 + 3 + 4 + 5"); err == nil ||
		!strings.Contains(err.Error(), "evaluation limit") {
		t.Fatalf("err = %v", err)
	}
}
