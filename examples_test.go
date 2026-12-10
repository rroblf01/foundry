package foundry_test

import (
	"os"
	"os/exec"
	"testing"
)

// TestExampleBlogBuilds keeps the committed example project compiling.
func TestExampleBlogBuilds(t *testing.T) {
	if _, err := os.Stat("examples/blog/go.mod"); err != nil {
		t.Fatalf("example project is missing: %v", err)
	}
	command := exec.Command("go", "build", "./...")
	command.Dir = "examples/blog"
	command.Env = append(os.Environ(), "GOPROXY=off")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("example build: %v\n%s", err, output)
	}
}
