package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/checks"
	"github.com/rroblf01/foundry/v3/conf"
)

func TestCheckTagsFailLevelAndSilencing(t *testing.T) {
	const marker = "https://clitest.invalid"
	checks.Register([]string{"clitest"}, func(_ context.Context, settings *conf.Settings) []checks.Check {
		// The registry is global: stay quiet for other tests.
		if settings.SiteURL != marker {
			return nil
		}
		return []checks.Check{{ID: "clitest.W001", Level: checks.Warning, Message: "careful"}}
	})
	run := func(settings *conf.Settings, args ...string) (int, string) {
		settings.SiteURL = marker
		var out, errOut bytes.Buffer
		code := Main(context.Background(), &Env{Settings: settings, Out: &out, Err: &errOut}, append([]string{"check"}, args...))
		return code, out.String() + errOut.String()
	}
	if code, out := run(&conf.Settings{}, "--tag", "clitest"); code != 0 || !strings.Contains(out, "clitest.W001") {
		t.Fatalf("tag = %d %s", code, out)
	}
	if code, out := run(&conf.Settings{}, "--tag=clitest", "--fail-level=WARNING"); code != 1 {
		t.Fatalf("fail level = %d %s", code, out)
	}
	silenced := &conf.Settings{SilencedSystemChecks: []string{"clitest.W001"}}
	if code, out := run(silenced, "-t", "clitest", "--fail-level", "warning"); code != 0 || !strings.Contains(out, "no issues (1 silenced)") {
		t.Fatalf("silenced = %d %s", code, out)
	}
	if code, out := run(&conf.Settings{}, "--list-tags"); code != 0 || !strings.Contains(out, "clitest") {
		t.Fatalf("list tags = %d %s", code, out)
	}
	for _, args := range [][]string{{"--tag", "nope"}, {"--fail-level", "LOUD"}, {"--tag"}, {"--bogus"}} {
		if code, out := run(&conf.Settings{}, args...); code != 1 {
			t.Errorf("%v = %d %s", args, code, out)
		}
	}
}
