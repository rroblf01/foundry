package shell

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/orm"
)

// Options configures a Shell.
type Options struct {
	// In, Out and Err are the standard streams.
	In  io.Reader
	Out io.Writer
	Err io.Writer

	// HistoryPath stores the entered lines. Empty disables history.
	HistoryPath string

	// Preload disables model preloading when false; the zero value preloads.
	NoPreload bool

	// MaxSteps bounds the number of AST nodes evaluated per line. Zero uses
	// 100000.
	MaxSteps int
}

// Shell is an interactive interpreter with persistent symbols.
type Shell struct {
	out      io.Writer
	err      io.Writer
	in       io.Reader
	symbols  map[string]any
	history  *history
	maxSteps int
	steps    int
	depth    int

	mu sync.Mutex
}

// New creates a shell and preloads every registered model.
func New(options Options) *Shell {
	if options.Out == nil {
		options.Out = io.Discard
	}
	if options.Err == nil {
		options.Err = io.Discard
	}
	maxSteps := options.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 100000
	}
	instance := &Shell{
		out:      options.Out,
		err:      options.Err,
		in:       options.In,
		symbols:  make(map[string]any),
		maxSteps: maxSteps,
	}
	instance.symbols["nil"] = nil
	instance.symbols["true"] = true
	instance.symbols["false"] = false
	if options.HistoryPath != "" {
		instance.history = loadHistory(options.HistoryPath)
	}
	if !options.NoPreload {
		instance.preload()
	}
	return instance
}

func (s *Shell) preload() {
	seen := make(map[string]bool)
	for _, ops := range orm.Operations() {
		name := ops.Name
		if seen[name] {
			name = ops.AppLabel + "." + name
		}
		seen[ops.Name] = true
		s.symbols[name] = &Model{Name: ops.Name, Objects: wrapQuery(ops.NewQuery())}
	}
}

// Symbols returns a copy of the current bindings.
func (s *Shell) Symbols() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]any, len(s.symbols))
	for key, value := range s.symbols {
		out[key] = value
	}
	return out
}

// ExecutionError reports a failed line without stopping the session.
type ExecutionError struct{ Err error }

func (e *ExecutionError) Error() string { return e.Err.Error() }
func (e *ExecutionError) Unwrap() error { return e.Err }

// Run evaluates one line, prints the result and records history.
func (s *Shell) Run(line string) error {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.history != nil {
		_ = s.history.append(line)
	}

	s.steps = 0
	s.depth = 0
	value, print, err := s.evaluate(line)
	if err != nil {
		fmt.Fprintf(s.err, "error: %v\n", err)
		return &ExecutionError{Err: err}
	}
	if print {
		fmt.Fprintln(s.out, formatValue(value))
	}
	return nil
}

// Loop runs an interactive session until EOF or exit.
func (s *Shell) Loop(banner string) error {
	if s.in == nil {
		return fmt.Errorf("shell: no input stream")
	}
	if file, ok := terminalFile(s.in); ok {
		return s.loopTerminal(file, banner)
	}
	if banner != "" {
		fmt.Fprintln(s.out, banner)
	}
	scanner := bufio.NewScanner(s.in)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for {
		fmt.Fprint(s.out, ">>> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		switch line {
		case "exit", "quit":
			return nil
		case "history":
			for _, entry := range s.historyEntries() {
				fmt.Fprintln(s.out, entry)
			}
			continue
		}
		_ = s.Run(line)
	}
	return scanner.Err()
}

func (s *Shell) historyEntries() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.history == nil {
		return nil
	}
	return append([]string(nil), s.history.lines...)
}

// history stores the entered lines in a file.
type history struct {
	path  string
	lines []string
}

func loadHistory(path string) *history {
	h := &history{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		return h
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			h.lines = append(h.lines, line)
		}
	}
	return h
}

func (h *history) append(line string) error {
	h.lines = append(h.lines, line)
	file, err := os.OpenFile(h.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = fmt.Fprintln(file, line)
	return err
}
