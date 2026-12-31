// Package autoreload rebuilds and restarts a program when its sources change,
// like Django's runserver reloader.
package autoreload

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

// Options configure Run.
type Options struct {
	// Dir holds the main package.
	Dir string
	// Args are the arguments of the rebuilt program.
	Args []string
	// Skip lists directories that are not watched, such as uploaded files.
	Skip []string
	// Interval is the time between checks, one second by default.
	Interval time.Duration
	Out, Err io.Writer
}

// Available reports whether dir holds the sources of a program and the go
// command can build them.
func Available(dir string) bool {
	if _, err := exec.LookPath("go"); err != nil {
		return false
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return false
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.PackageClauseOnly)
		if err == nil && file.Name.Name == "main" {
			return true
		}
	}
	return false
}

// Run builds and starts the program, and does it again each time a source file
// changes, until ctx is done. While a change does not compile the previous
// build keeps running.
func Run(ctx context.Context, options Options) error {
	if options.Interval <= 0 {
		options.Interval = time.Second
	}
	temp, err := os.MkdirTemp("", "foundry-runserver-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)

	var running *process
	defer func() { running.stop() }()
	builds := 0
	start := func() {
		builds++
		binary := filepath.Join(temp, fmt.Sprintf("app%d", builds))
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		if err := build(ctx, options, binary); err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(options.Err, "autoreload: build failed: %v\n", err)
			}
			return
		}
		previous := running
		previous.stop()
		running, err = run(options, binary)
		if err != nil {
			fmt.Fprintf(options.Err, "autoreload: %v\n", err)
		}
		if previous != nil {
			_ = os.Remove(previous.path)
		}
	}

	seen := snapshot(options)
	fmt.Fprintln(options.Out, "Watching for file changes; use --noreload to disable.")
	start()
	ticker := time.NewTicker(options.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		current := snapshot(options)
		if maps.Equal(seen, current) {
			continue
		}
		fmt.Fprintf(options.Out, "%s changed, reloading.\n", changed(seen, current))
		seen = current
		start()
	}
}

func build(ctx context.Context, options Options, binary string) error {
	args := []string{"build", "-o", binary}
	// Build with the tags of the running program.
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "-tags" && setting.Value != "" {
				args = append(args, "-tags", setting.Value)
			}
		}
	}
	command := exec.CommandContext(ctx, "go", append(args, ".")...)
	command.Dir = options.Dir
	command.Stdout, command.Stderr = options.Out, options.Err
	return command.Run()
}

type process struct {
	path string
	cmd  *exec.Cmd
	done chan struct{}
}

func run(options Options, binary string) (*process, error) {
	command := exec.Command(binary, options.Args...)
	command.Dir = options.Dir
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, options.Out, options.Err
	command.WaitDelay = time.Second
	if err := command.Start(); err != nil {
		return nil, err
	}
	started := &process{path: binary, cmd: command, done: make(chan struct{})}
	go func() {
		_ = command.Wait()
		close(started.done)
	}()
	return started, nil
}

// stop interrupts the program and kills it if it does not leave.
func (p *process) stop() {
	if p == nil {
		return
	}
	if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
		_ = p.cmd.Process.Kill()
	}
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

// snapshot records the modification time and size of the watched files.
func snapshot(options Options) map[string]string {
	files := make(map[string]string)
	_ = filepath.WalkDir(options.Dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != options.Dir && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata" || skipped(options, path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !watched(path) {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			files[path] = fmt.Sprint(info.ModTime().UnixNano(), " ", info.Size())
		}
		return nil
	})
	return files
}

func skipped(options Options, path string) bool {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(options.Skip, func(skip string) bool {
		other, err := filepath.Abs(skip)
		return skip != "" && err == nil && other == absolute
	})
}

// watched reports whether a change to path needs a new process: sources,
// module files, and the templates and translations loaded at start-up.
func watched(path string) bool {
	name := filepath.Base(path)
	switch {
	case strings.HasPrefix(name, "."), strings.HasSuffix(name, "_test.go"):
		return false
	case name == "go.mod", name == "go.sum":
		return true
	}
	switch filepath.Ext(name) {
	case ".go", ".po", ".mo":
		return true
	}
	return strings.Contains(filepath.ToSlash(path), "/templates/")
}

func changed(before, after map[string]string) string {
	for path, state := range after {
		if before[path] != state {
			return path
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			return path
		}
	}
	return "a file"
}
