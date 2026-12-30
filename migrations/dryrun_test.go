package migrations

import "testing"

func TestParseDryRun(t *testing.T) {
	options, err := parseMakeMigrations([]string{"--dry-run", "shop"})
	if err != nil || !options.dryRun || len(options.apps) != 1 {
		t.Fatalf("options = %+v, %v", options, err)
	}
}
