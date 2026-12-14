package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/conf"
	"github.com/rroblf01/foundry/v2/internal/buildinfo"
)

func newEnv(out, errOut *bytes.Buffer) *Env {
	return &Env{Settings: &conf.Settings{}, Out: out, Err: errOut}
}

func registerTestCommand(t *testing.T, name string, run RunFunc) {
	t.Helper()
	Register(Command{Name: name, Usage: name, Summary: "test command", Run: run})
}

func TestMainDispatchesCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	registerTestCommand(t, "test-echo", func(_ context.Context, env *Env, args []string) error {
		_, err := env.Out.Write([]byte(strings.Join(args, ",")))
		return err
	})

	code := Main(context.Background(), newEnv(&out, &errOut), []string{"test-echo", "a", "b"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errOut.String())
	}
	if got, want := out.String(), "a,b"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestMainReportsCommandErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	registerTestCommand(t, "test-fail", func(context.Context, *Env, []string) error {
		return errors.New("boom")
	})

	code := Main(context.Background(), newEnv(&out, &errOut), []string{"test-fail"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "boom") {
		t.Errorf("stderr = %q, want it to contain boom", errOut.String())
	}
}

func TestMainUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), []string{"nope"})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), `unknown command "nope"`) {
		t.Errorf("stderr = %q, want unknown command message", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Available commands:") {
		t.Errorf("stderr = %q, want help output", errOut.String())
	}
}

func TestMainWithoutArgumentsShowsHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), nil)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, want := range []string{"Foundry", "Available commands:", "version", "check"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help output missing %q:\n%s", want, out.String())
		}
	}
}

func TestHelpForCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), []string{"help", "version"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "Usage: foundry version") {
		t.Errorf("output = %q, want usage line", out.String())
	}
}

func TestHelpForUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), []string{"help", "nope"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestVersionCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), []string{"version"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got, want := out.String(), "Foundry "+buildinfo.Version+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestCheckCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), newEnv(&out, &errOut), []string{"check"})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "no issues") {
		t.Errorf("stdout = %q, want a clean bill of health", out.String())
	}
}

func TestMainNilEnvironment(t *testing.T) {
	if code := Main(context.Background(), nil, []string{"help"}); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestAllIsSorted(t *testing.T) {
	all := All()
	for i := 1; i < len(all); i++ {
		if all[i-1].Name > all[i].Name {
			t.Fatalf("All() is not sorted: %v", all)
		}
	}
}

func TestCheckDeployCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	env := &Env{Settings: &conf.Settings{Debug: true, SecretKey: "short"}, Out: &out, Err: &errOut}
	code := Main(context.Background(), env, []string{"check", "--deploy"})
	if code != 0 {
		t.Fatalf("exit code = %d (stderr: %s)", code, errOut.String())
	}
	for _, want := range []string{"security.W018", "security.W004", "security.W008", "security.W009"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("deploy output missing %s:\n%s", want, out.String())
		}
	}
}
