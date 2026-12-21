// Package testenv centralizes environment-gated integration test handling.
package testenv

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Skip skips the current test when an external service or extension required
// by requirement is unavailable. When TEST_REQUIRE_SERVICES lists one of the
// requirement names (comma or whitespace separated), the test fails instead
// so CI cannot pass by silently skipping an integration suite.
func Skip(t testing.TB, requirement, format string, args ...any) {
	t.Helper()
	if Required(requirement, os.Getenv("TEST_REQUIRE_SERVICES")) {
		t.Fatalf("required integration dependency unavailable (%s): %s", requirement, fmt.Sprintf(format, args...))
	}
	t.Skipf(format, args...)
}

// Required reports whether any dependency named in requirement is listed in
// the configured TEST_REQUIRE_SERVICES value.
func Required(requirement, configured string) bool {
	if configured == "" {
		return false
	}
	required := splitList(configured)
	for _, want := range splitList(requirement) {
		for _, current := range required {
			if want == current {
				return true
			}
		}
	}
	return false
}

func splitList(value string) []string {
	var out []string
	for _, item := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}
