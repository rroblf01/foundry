package shell

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

type shellErrStruct struct{}

func (shellErrStruct) Error() string { return "struct error" }

type shellHelper struct {
	FieldFunc func(int) int
}

func (shellHelper) Add(one int, two int) int { return one + two }
func (shellHelper) Prefix(prefix string, nums ...int) string {
	return prefix
}
func (shellHelper) Nilable(value *int) string {
	if value == nil {
		return "nil"
	}
	return "set"
}
func (shellHelper) NoReturn()              {}
func (shellHelper) Pair3() (int, int, int) { return 1, 2, 3 }
func (shellHelper) NilError() (int, error) { return 5, nil }
func (shellHelper) StructError() (int, shellErrStruct) {
	return 0, shellErrStruct{}
}
func (shellHelper) Panics() int { panic("shell helper panic") }

type stupidReader struct{}

func (stupidReader) Read([]byte) (int, error) { return 0, errors.New("read boom") }

func TestShellOptionsDefaultsAndSymbols(t *testing.T) {
	instance := New(Options{NoPreload: true})
	if instance.out != io.Discard || instance.err != io.Discard {
		t.Fatal("default writers were not set to io.Discard")
	}
	if instance.maxSteps != 100000 {
		t.Fatalf("maxSteps = %d", instance.maxSteps)
	}
	if _, ok := instance.Symbols()["ShellItem"]; ok {
		t.Fatal("NoPreload still loaded models")
	}
	instance.symbols["value"] = 1
	copied := instance.Symbols()
	copied["value"] = 2
	if instance.Symbols()["value"] != 1 {
		t.Fatal("Symbols returned the internal map")
	}
	if err := instance.Run("   "); err != nil {
		t.Fatalf("blank line = %v", err)
	}
	if err := instance.Run("1 / 0"); err == nil {
		t.Fatal("division by zero succeeded")
	} else {
		var execution *ExecutionError
		if !errors.As(err, &execution) || execution.Error() == "" || execution.Unwrap() == nil {
			t.Fatalf("execution error = %#v", err)
		}
	}
}

func TestShellExpressionsAndFormats(t *testing.T) {
	instance, out, errOut := newTestShell(t)
	instance.symbols["helper"] = shellHelper{FieldFunc: func(v int) int { return v * 2 }}
	instance.symbols["funcValue"] = func(args ...any) (any, error) { return len(args), nil }
	instance.symbols["plainHelper"] = shellHelper{}
	run := func(line, want string) {
		t.Helper()
		out.Reset()
		errOut.Reset()
		if err := instance.Run(line); err != nil {
			t.Fatalf("%s: %v (%s)", line, err, errOut.String())
		}
		if got := out.String(); got != want {
			t.Errorf("%s = %q, want %q", line, got, want)
		}
	}
	run("3.5 + 1.5", "5\n")
	run("3.5 - 1.0", "2.5\n")
	run("2.5 * 2", "5\n")
	run("7.0 / 2", "3.5\n")
	run("10 % 4", "2\n")
	run("-5", "-5\n")
	run("-2.5", "-2.5\n")
	run("+'x'", "\"x\"\n")
	run("'a' < 'b'", "true\n")
	run("'b' >= 'a'", "true\n")
	run("2 <= 2", "true\n")
	run("2 != 3", "true\n")
	run("nil == nil", "true\n")
	run("false && missing", "false\n")
	run("true || missing", "true\n")
	run("true && 1", "true\n")
	run("false || 0", "false\n")
	run("map[string]any{\"b\": 2, \"a\": 1}", "map{a: 1, b: 2}\n")
	run("[]any{1, 2, 3}", "[1, 2, 3]\n")
	run("nil", "nil\n")
	run("true", "true\n")
	run("'\\u00f1'", "\"ñ\"\n")
	run("len(\"abc\")", "3\n")
	run("len([]any{1, 2})", "2\n")
	run("len(nil)", "0\n")
	run("len(map[string]any{\"a\": 1})", "1\n")
	run("int64(\"12\")", "12\n")
	run("int64(1.9)", "1\n")
	run("float64(2)", "2\n")
	run("string(12)", "\"12\"\n")
	run("bool(\"\")", "false\n")
	run("funcValue(1, 2)", "2\n")
	run("helper.Add(2, 3)", "5\n")
	run("helper.Prefix('p', 1, 2)", "\"p\"\n")
	run("helper.Nilable(nil)", "\"nil\"\n")
	run("helper.NoReturn()", "nil\n")
	run("helper.Pair3()", "(1, 2, 3)\n")
	run("helper.NilError()", "5\n")
	run("helper.FieldFunc(4)", "8\n")

	// Assignment statements do not print, increment/decrement update symbols.
	run("counter := 1", "")
	run("counter++", "")
	run("counter", "2\n")
	run("counter--", "")
	run("counter", "1\n")

	// Struct, pointer and slice formatting.
	run("plainHelper", "{FieldFunc:<nil>}\n")
	run("map[string]any{\"a\": 1}[\"missing\"]", "nil\n")
	run("map[string]any{\"a\": 1}[2]", "nil\n")
	instance.symbols["ptr"] = &struct{ Value int }{Value: 7}
	run("ptr", "{Value:7}\n")
	instance.symbols["intPtr"] = func() *int { v := 4; return &v }()
	run("intPtr", "4\n")
	var nilPtr *int
	instance.symbols["nilPtr"] = nilPtr
	run("nilPtr", "nil\n")

	// Errors exercise the remaining expression branches.
	for _, line := range []string{
		"1i",
		"- 'x'",
		"'a' + 1",
		"1 / 0.0",
		"len()",
		"len(5)",
		"int64(\"bad\")",
		"float64(\"bad\")",
		"unknown(1)",
		"helper.Add(1)",
		"helper.Add(1, 2, 3)",
		"helper.Missing()",
		"helper.Panics()",
		"helper.StructError()",
		"missing",
		"[]any{1}[5]",
		"[]any{1}[\"bad\"]",
		"nil[0]",
		"5[0]",
		"1, helper.Pair3()",
		"x.y = 1",
		"for {}",
	} {
		out.Reset()
		errOut.Reset()
		if err := instance.Run(line); err == nil {
			t.Errorf("%q unexpectedly succeeded", line)
		}
	}
}

func TestShellEvaluationEdgeErrors(t *testing.T) {
	instance, _, _ := newTestShell(t)
	// Direct helper calls cover nil-pointer guards and error paths.
	if _, _, err := lengthOf((*int)(nil)); err != nil {
		t.Fatalf("lengthOf nil pointer = %v", err)
	}
	if _, err := indexValue((*[]int)(nil), int64(0)); err == nil {
		t.Fatal("indexing a nil pointer succeeded")
	}
	if _, err := accessMember(nil, "X"); err == nil {
		t.Fatal("member access on nil succeeded")
	}
	var nilHelper *shellHelper
	if _, err := accessMember(nilHelper, "X"); err == nil {
		t.Fatal("member access on typed nil succeeded")
	}
	if _, err := accessMember(map[int]string{1: "a"}, "missing"); err == nil {
		t.Fatal("non-string map key lookup succeeded")
	}
	if err := instance.Run("x := "); err == nil {
		t.Fatal("incomplete assignment succeeded")
	}

	// Evaluation depth limit.
	line := strings.Repeat("(", 520) + "1" + strings.Repeat(")", 520)
	if err := instance.Run(line); err == nil || !strings.Contains(err.Error(), "nesting limit") {
		t.Fatalf("depth limit error = %v", err)
	}
	// Unsupported composite literal.
	if err := instance.Run("int{}"); err == nil {
		t.Fatal("unsupported composite literal succeeded")
	}
}

func TestShellLoopAndHistoryEdges(t *testing.T) {
	var out, errOut bytes.Buffer
	instance := New(Options{Out: &out, Err: &errOut})
	if err := instance.Loop(""); err == nil || !strings.Contains(err.Error(), "no input stream") {
		t.Fatalf("nil input error = %v", err)
	}
	instance = New(Options{In: stupidReader{}, Out: &out, Err: &errOut})
	if err := instance.Loop(""); err == nil || !strings.Contains(err.Error(), "read boom") {
		t.Fatalf("scanner error = %v", err)
	}

	path := filepath.Join(t.TempDir(), "history")
	out.Reset()
	instance = New(Options{In: strings.NewReader("1 + 1\nhistory\nquit\n"), Out: &out, Err: &errOut, HistoryPath: path})
	if err := instance.Loop("banner"); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"banner", ">>> ", "2", "1 + 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("loop output missing %q: %q", want, text)
		}
	}

	// History append failures are ignored, and a missing file loads empty.
	directory := t.TempDir()
	instance = New(Options{HistoryPath: directory, NoPreload: true})
	if err := instance.Run("1 + 2"); err != nil {
		t.Fatalf("run with failing history = %v", err)
	}
	if entries := New(Options{HistoryPath: filepath.Join(directory, "missing"), NoPreload: true}).historyEntries(); len(entries) != 0 {
		t.Fatalf("missing history = %v", entries)
	}
	if entries := New(Options{NoPreload: true}).historyEntries(); entries != nil {
		t.Fatalf("nil history = %v", entries)
	}
}

func TestShellQueryHelpers(t *testing.T) {
	ctx := context.Background()
	restore := orm.SetDatabase(shellDB)
	defer restore()
	if _, err := orm.Objects[ShellItem]().Filter("ID__gte", 0).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		item := ShellItem{Name: name}
		if err := orm.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	instance, _, _ := newTestShell(t)
	model, ok := instance.Symbols()["ShellItem"].(*Model)
	if !ok {
		t.Fatal("ShellItem model symbol missing")
	}
	count, err := model.Objects.Exclude("Name", "Alpha").Limit(2).Count()
	if err != nil || count != 2 {
		t.Fatalf("exclude/limit count = %d, %v", count, err)
	}
	items, err := model.Objects.OrderBy("Name").Limit(1).All()
	if err != nil || len(items) != 1 {
		t.Fatalf("limit all = %d, %v", len(items), err)
	}
	if _, err := model.Objects.Filter("Missing", 1).All(); err == nil {
		t.Fatal("invalid filter field succeeded")
	}
}

func TestShellCommandAndTerminalHelpers(t *testing.T) {
	if command, ok := cli.Lookup("shell"); !ok || command.Run == nil {
		t.Fatal("shell command not registered")
	}
	t.Setenv("FOUNDRY_SHELL_HISTORY", filepath.Join(t.TempDir(), "history"))
	var out, errOut bytes.Buffer
	env := &cli.Env{In: strings.NewReader(""), Out: &out, Err: &errOut}
	if err := runShell(context.Background(), env, []string{"-c", "1 + 1"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatalf("runShell -c output = %q", out.String())
	}
	out.Reset()
	if err := runShell(context.Background(), env, []string{"-command", "2 + 2"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n" {
		t.Fatalf("runShell -command output = %q", out.String())
	}
	if err := runShell(context.Background(), env, []string{"-bad"}); err == nil {
		t.Fatal("invalid flag accepted")
	}
	empty := &cli.Env{Out: &out, Err: &errOut}
	if err := runShell(context.Background(), empty, nil); err == nil {
		t.Fatal("runShell without stdin succeeded")
	}
}
