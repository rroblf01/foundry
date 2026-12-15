//go:build linux

package shell

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestShellTerminalHelpersLinux(t *testing.T) {
	if file, ok := terminalFile(strings.NewReader("x")); ok || file != nil {
		t.Fatal("non-file reader reported as terminal")
	}
	tmp, err := os.Create(filepath.Join(t.TempDir(), "not-tty"))
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	if file, ok := terminalFile(tmp); ok || file != nil {
		t.Fatal("regular file reported as terminal")
	}
	if _, err := makeRaw(tmp.Fd()); err == nil {
		t.Fatal("makeRaw on regular file succeeded")
	}
	restoreTerminal(tmp.Fd(), syscall.Termios{})
}

func TestTerminalLineEditing(t *testing.T) {
	instance, out, _ := newTestShell(t)
	instance.symbols["alpha1"] = 1
	instance.symbols["alpha2"] = 2
	reader := bufio.NewReader(strings.NewReader("ab\x7fcd\x1b[D\x1b[D\x1b[C\r"))
	line, err := instance.readLineTerminal(reader, ">>> ")
	if err != nil || line != "acd" {
		t.Fatalf("readLine = %q, %v", line, err)
	}
	if !strings.Contains(out.String(), ">>> ") {
		t.Fatalf("prompt missing: %q", out.String())
	}

	cases := []struct {
		input string
		want  string
	}{
		{"abc def\x17\r", "abc "},
		{"abc\x01X\x05Y\r", "XabcY"},
		{"abcdef\x1b[D\x1b[D\x1b[D\x0b\r", "abc"},
		{"abcd\x1b[D\x1b[D\x15X\r", "Xcd"},
		{"abc\x0c\r", "abc"},
		{"\x02ñ\r", "ñ"},
	}
	for _, test := range cases {
		line, err := instance.readLineTerminal(bufio.NewReader(strings.NewReader(test.input)), ">>> ")
		if err != nil || line != test.want {
			t.Errorf("input %q = %q, %v (want %q)", test.input, line, err, test.want)
		}
	}

	reader = bufio.NewReader(strings.NewReader("\x04"))
	if _, err := instance.readLineTerminal(reader, ">>> "); !errors.Is(err, io.EOF) {
		t.Fatalf("Ctrl-D EOF = %v", err)
	}
	reader = bufio.NewReader(strings.NewReader("ab\x1b[D\x04\r"))
	if line, err := instance.readLineTerminal(reader, ">>> "); err != nil || line != "a" {
		t.Fatalf("Ctrl-D delete = %q, %v", line, err)
	}
	reader = bufio.NewReader(strings.NewReader("ab\x03"))
	if _, err := instance.readLineTerminal(reader, ">>> "); !errors.Is(err, errInterrupt) {
		t.Fatalf("Ctrl-C = %v", err)
	}

	instance.history = &history{path: filepath.Join(t.TempDir(), "h"), lines: []string{"first", "second"}}
	reader = bufio.NewReader(strings.NewReader("\x1b[A\x1b[A\x1b[B\x1b[B\r"))
	if line, err := instance.readLineTerminal(reader, ">>> "); err != nil || line != "" {
		t.Fatalf("history navigation = %q, %v", line, err)
	}

	out.Reset()
	reader = bufio.NewReader(strings.NewReader("Shel\t\r"))
	if line, err := instance.readLineTerminal(reader, ">>> "); err != nil || line != "ShellItem" {
		t.Fatalf("single completion = %q, %v", line, err)
	}
	out.Reset()
	reader = bufio.NewReader(strings.NewReader("alpha\t\r"))
	if line, err := instance.readLineTerminal(reader, ">>> "); err != nil || line != "alpha" {
		t.Fatalf("multiple completion = %q, %v", line, err)
	}
	if !strings.Contains(out.String(), "alpha1") || !strings.Contains(out.String(), "alpha2") {
		t.Fatalf("completion output = %q", out.String())
	}

	editor := &lineEditor{}
	if editor.backspace() || editor.delete() || editor.deleteWord() {
		t.Fatal("empty editor reported edits")
	}
	editor.move(-5)
	if editor.cursor != 0 {
		t.Fatalf("cursor = %d", editor.cursor)
	}
	editor.move(5)
	if editor.cursor != 0 {
		t.Fatalf("cursor after end = %d", editor.cursor)
	}
	for _, r := range "  hello world" {
		editor.insert(r)
	}
	editor.move(-5)
	editor.killAfter()
	if editor.line() != "  hello " {
		t.Fatalf("killAfter = %q", editor.line())
	}
	editor.end()
	editor.deleteWord()
	if editor.line() != "  " {
		t.Fatalf("deleteWord = %q", editor.line())
	}
	editor.move(1)
	editor.killBefore()
	if editor.line() != "" || editor.cursor != 0 {
		t.Fatalf("killBefore = %q", editor.line())
	}
	if start, prefix, matches := editor.completionMatches([]string{"x"}); start != 0 || prefix != "" || matches != nil {
		t.Fatalf("empty completion = %d %q %v", start, prefix, matches)
	}
	for _, r := range "ab" {
		editor.insert(r)
	}
	if _, _, matches := editor.completionMatches([]string{"ab", "abc", "abc", "abd"}); len(matches) != 2 {
		t.Fatalf("filtered matches = %v", matches)
	}
	if isWordRune('-') {
		t.Fatal("- treated as word rune")
	}
}

func TestReadEscapeAndCompletionHelpersLinux(t *testing.T) {
	editor := &lineEditor{history: []string{"one"}, histIndex: 1}
	escape := func(input string) error {
		return readEscape(bufio.NewReader(strings.NewReader(input)), editor)
	}
	if err := escape("x"); err != nil {
		t.Fatal(err)
	}
	for _, sequence := range []string{"[A", "[B", "[C", "[D", "[H", "[F", "[1~", "[4~", "[3x", "[?x"} {
		editor.buffer = []rune("ab")
		editor.cursor = 1
		if err := escape(sequence); err != nil {
			t.Errorf("escape %q: %v", sequence, err)
		}
	}
	if err := escape("["); err == nil {
		t.Fatal("truncated escape succeeded")
	}
	if err := readEscape(bufio.NewReader(strings.NewReader("")), editor); err == nil {
		t.Fatal("EOF escape succeeded")
	}

	instance, out, _ := newTestShell(t)
	editor = &lineEditor{}
	for _, r := range "zz" {
		editor.insert(r)
	}
	instance.completeLine(editor, ">>> ")
	if out.Len() != 0 {
		t.Fatalf("no-match completion wrote output: %q", out.String())
	}
}
