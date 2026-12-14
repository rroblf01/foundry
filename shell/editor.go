package shell

import (
	"sort"
	"strings"
	"unicode"
)

// lineEditor is the pure editing state used by the terminal front end. It is
// kept separate so insertion, history and completion can be tested without a
// TTY.
type lineEditor struct {
	buffer    []rune
	cursor    int
	history   []string
	histIndex int
	draft     []rune
}

func (e *lineEditor) setHistory(lines []string) {
	e.history = append([]string(nil), lines...)
	e.histIndex = len(e.history)
	e.draft = nil
}

func (e *lineEditor) line() string { return string(e.buffer) }

func (e *lineEditor) insert(r rune) {
	e.buffer = append(e.buffer, 0)
	copy(e.buffer[e.cursor+1:], e.buffer[e.cursor:])
	e.buffer[e.cursor] = r
	e.cursor++
}

func (e *lineEditor) backspace() bool {
	if e.cursor == 0 {
		return false
	}
	e.buffer = append(e.buffer[:e.cursor-1], e.buffer[e.cursor:]...)
	e.cursor--
	return true
}

func (e *lineEditor) delete() bool {
	if e.cursor >= len(e.buffer) {
		return false
	}
	e.buffer = append(e.buffer[:e.cursor], e.buffer[e.cursor+1:]...)
	return true
}

func (e *lineEditor) move(delta int) {
	e.cursor += delta
	if e.cursor < 0 {
		e.cursor = 0
	}
	if e.cursor > len(e.buffer) {
		e.cursor = len(e.buffer)
	}
}

func (e *lineEditor) home() { e.cursor = 0 }
func (e *lineEditor) end()  { e.cursor = len(e.buffer) }

func (e *lineEditor) killBefore() {
	e.buffer = append([]rune(nil), e.buffer[e.cursor:]...)
	e.cursor = 0
}

func (e *lineEditor) killAfter() {
	e.buffer = e.buffer[:e.cursor]
}

func (e *lineEditor) deleteWord() bool {
	if e.cursor == 0 {
		return false
	}
	start := e.cursor
	for start > 0 && unicode.IsSpace(e.buffer[start-1]) {
		start--
	}
	for start > 0 && !unicode.IsSpace(e.buffer[start-1]) {
		start--
	}
	e.buffer = append(e.buffer[:start], e.buffer[e.cursor:]...)
	e.cursor = start
	return true
}

func (e *lineEditor) previousHistory() bool {
	if len(e.history) == 0 || e.histIndex == 0 {
		return false
	}
	if e.histIndex == len(e.history) {
		e.draft = append([]rune(nil), e.buffer...)
	}
	e.histIndex--
	e.buffer = []rune(e.history[e.histIndex])
	e.cursor = len(e.buffer)
	return true
}

func (e *lineEditor) nextHistory() bool {
	if e.histIndex >= len(e.history) {
		return false
	}
	e.histIndex++
	if e.histIndex == len(e.history) {
		e.buffer = append([]rune(nil), e.draft...)
	} else {
		e.buffer = []rune(e.history[e.histIndex])
	}
	e.cursor = len(e.buffer)
	return true
}

func (e *lineEditor) word() (int, string) {
	start := e.cursor
	for start > 0 && isWordRune(e.buffer[start-1]) {
		start--
	}
	return start, string(e.buffer[start:e.cursor])
}

func isWordRune(r rune) bool {
	return r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// completionMatches returns the sorted candidates with the current prefix.
func (e *lineEditor) completionMatches(candidates []string) (int, string, []string) {
	start, prefix := e.word()
	if prefix == "" {
		return start, prefix, nil
	}
	seen := make(map[string]bool)
	var matches []string
	for _, candidate := range candidates {
		if candidate == prefix || !strings.HasPrefix(candidate, prefix) {
			continue
		}
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		matches = append(matches, candidate)
	}
	sort.Strings(matches)
	return start, prefix, matches
}

// applyCompletion replaces the current word with candidate.
func (e *lineEditor) applyCompletion(start int, candidate string) {
	replacement := []rune(candidate)
	e.buffer = append(e.buffer[:start], append(replacement, e.buffer[e.cursor:]...)...)
	e.cursor = start + len(replacement)
}
