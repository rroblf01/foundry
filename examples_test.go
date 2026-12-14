package foundry_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestExampleProjectsBuild keeps the committed example projects compiling.
func TestExampleProjectsBuild(t *testing.T) {
	for _, dir := range []string{"examples/blog", "examples/saas", "examples/custom-admin"} {
		t.Run(strings.TrimPrefix(dir, "examples/"), func(t *testing.T) {
			if _, err := os.Stat(dir + "/go.mod"); err != nil {
				t.Fatalf("example project is missing: %v", err)
			}
			command := exec.Command("go", "build", "./...")
			command.Dir = dir
			command.Env = append(os.Environ(), "GOPROXY=off")
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("example build: %v\n%s", err, output)
			}
		})
	}
}

func TestExampleProjectsTest(t *testing.T) {
	for _, dir := range []string{"examples/saas", "examples/custom-admin"} {
		t.Run(strings.TrimPrefix(dir, "examples/"), func(t *testing.T) {
			command := exec.Command("go", "test", "./...")
			command.Dir = dir
			command.Env = append(os.Environ(), "GOPROXY=off")
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("example tests: %v\n%s", err, output)
			}
		})
	}
}
