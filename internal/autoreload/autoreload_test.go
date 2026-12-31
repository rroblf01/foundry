package autoreload

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type output struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *output) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(data)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

func TestRunRebuildsOnChange(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	program := func(version string) string {
		return "package main\n\nimport (\n\t\"fmt\"\n\t\"time\"\n)\n\nfunc main() {\n\tfmt.Println(\"running " + version + "\")\n\ttime.Sleep(time.Minute)\n}\n"
	}
	if Available(dir) {
		t.Fatal("an empty directory is available")
	}
	write("go.mod", "module example.com/app\n\ngo 1.24\n")
	write("main.go", program("one"))
	if !Available(dir) {
		t.Fatal("a main package is not available")
	}

	out := &output{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{Dir: dir, Interval: 20 * time.Millisecond, Out: out, Err: out})
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	wait := func(text string) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !strings.Contains(out.String(), text); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %q", text, out.String())
			}
		}
	}
	wait("running one")
	write("main.go", "package main\n\nfunc main() { broken }\n")
	wait("autoreload: build failed")
	write("main.go", program("three"))
	wait("running three")
}
