package foundry_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
)

const rootTestApp = "example.com/foundrytest"

func testSettings() foundry.Settings {
	foundry.RegisterApp(foundry.AppConfig{Name: rootTestApp})
	return foundry.Settings{
		SecretKey:     "0123456789abcdef0123456789abcdef",
		Debug:         true,
		InstalledApps: []string{rootTestApp},
		Databases: map[string]foundry.Database{
			"default": {Engine: foundry.EngineSQLite, Path: ":memory:"},
		},
	}
}

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = foundry.Main(context.Background(), testSettings(), args, foundry.IO{Out: &out, Err: &errOut})
	return code, out.String(), errOut.String()
}

func TestMainCheck(t *testing.T) {
	code, stdout, stderr := run(t, "check")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr)
	}
	if !strings.Contains(stdout, "no issues") {
		t.Errorf("stdout = %q, want no issues", stdout)
	}
}

func TestMainVersion(t *testing.T) {
	code, stdout, _ := run(t, "version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, foundry.Version) {
		t.Errorf("stdout = %q, want version %q", stdout, foundry.Version)
	}
}

func TestMainUnknownCommand(t *testing.T) {
	code, _, stderr := run(t, "does-not-exist")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unknown command") {
		t.Errorf("stderr = %q, want unknown command", stderr)
	}
}

func TestMainInvalidSettings(t *testing.T) {
	var out, errOut bytes.Buffer
	code := foundry.Main(context.Background(), foundry.Settings{}, []string{"check"}, foundry.IO{Out: &out, Err: &errOut})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "SecretKey") {
		t.Errorf("stderr = %q, want a SecretKey error", errOut.String())
	}
}

func TestVersionConstant(t *testing.T) {
	if foundry.Version == "" {
		t.Fatal("Version is empty")
	}
}

func TestConfigureAcceptsSettings(t *testing.T) {
	if err := foundry.Configure(testSettings()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
}

func TestTestServerMissingFixture(t *testing.T) {
	code, _, stderr := run(t, "testserver", "--fixture=/nonexistent/foundry-fixture.json")
	if code == 0 {
		t.Fatal("testserver without a fixture unexpectedly started")
	}
	if !strings.Contains(stderr, "fixture") {
		t.Fatalf("stderr = %q", stderr)
	}
}
