package shell

import (
	"strings"
	"testing"
)

func TestLineEditorBasics(t *testing.T) {
	editor := &lineEditor{}
	for _, r := range "hello" {
		editor.insert(r)
	}
	editor.move(-2)
	editor.insert('X')
	if got := editor.line(); got != "helXlo" {
		t.Fatalf("line = %q", got)
	}
	if !editor.backspace() || editor.line() != "hello" {
		t.Fatalf("backspace = %q", editor.line())
	}
	editor.home()
	if !editor.delete() || editor.line() != "ello" {
		t.Fatalf("delete = %q", editor.line())
	}
	editor.end()
	editor.insert('!')
	editor.killBefore()
	if editor.line() != "" || editor.cursor != 0 {
		t.Fatalf("killBefore = %q cursor=%d", editor.line(), editor.cursor)
	}
}

func TestLineEditorHistory(t *testing.T) {
	editor := &lineEditor{}
	editor.setHistory([]string{"one", "two"})
	editor.insert('x')
	if !editor.previousHistory() || editor.line() != "two" {
		t.Fatalf("previous = %q", editor.line())
	}
	if !editor.previousHistory() || editor.line() != "one" {
		t.Fatalf("previous2 = %q", editor.line())
	}
	if editor.previousHistory() {
		t.Fatal("history moved past the first entry")
	}
	if !editor.nextHistory() || editor.line() != "two" {
		t.Fatalf("next = %q", editor.line())
	}
	if !editor.nextHistory() || editor.line() != "x" {
		t.Fatalf("draft = %q", editor.line())
	}
	if editor.nextHistory() {
		t.Fatal("history moved past the draft")
	}
}

func TestLineEditorCompletion(t *testing.T) {
	editor := &lineEditor{}
	for _, r := range "Sh" {
		editor.insert(r)
	}
	start, prefix, matches := editor.completionMatches([]string{"ShellItem", "ShellDB", "Other"})
	if prefix != "Sh" || len(matches) != 2 {
		t.Fatalf("prefix=%q matches=%v", prefix, matches)
	}
	editor.applyCompletion(start, "ShellItem")
	if editor.line() != "ShellItem" {
		t.Fatalf("applied = %q", editor.line())
	}

	editor = &lineEditor{}
	for _, r := range "Shell" {
		editor.insert(r)
	}
	start, _, matches = editor.completionMatches([]string{"ShellItem"})
	if len(matches) != 1 {
		t.Fatalf("matches = %v", matches)
	}
	editor.applyCompletion(start, matches[0])
	if strings.TrimSpace(editor.line()) != "ShellItem" {
		t.Fatalf("line = %q", editor.line())
	}

	editor = &lineEditor{}
	for _, r := range "  Sh" {
		editor.insert(r)
	}
	start, _, matches = editor.completionMatches([]string{"ShellItem"})
	editor.applyCompletion(start, matches[0])
	if editor.line() != "  ShellItem" {
		t.Fatalf("indented = %q", editor.line())
	}
}

func TestCompletionCandidatesIncludeSymbolsAndCommands(t *testing.T) {
	instance, _, _ := newTestShell(t)
	candidates := instance.completionCandidates()
	joined := strings.Join(candidates, ",")
	for _, want := range []string{"ShellItem", "exit", "history", "quit"} {
		if !strings.Contains(joined, want) {
			t.Errorf("candidates missing %q: %v", want, candidates)
		}
	}
}
