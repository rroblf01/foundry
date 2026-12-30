package testcase

import (
	"context"
	"slices"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

// OverrideSettings changes settings until the test ends, like Django's
// override_settings. Settings are global, so do not use it in parallel tests.
// Values that a component read when it was built, such as a middleware
// option, keep their old value: build the component after the override.
//
//	testcase.OverrideSettings(t, func(s *conf.Settings) { s.Debug = true })
func OverrideSettings(t testing.TB, change func(*conf.Settings)) {
	t.Helper()
	restore, err := conf.Override(change)
	if err != nil {
		t.Fatalf("testcase: override settings: %v", err)
	}
	t.Cleanup(restore)
}

// CaptureOnCommitCallbacks runs fn and returns the orm.OnCommit callbacks it
// registered through the context it receives, without waiting for a commit,
// like Django's captureOnCommitCallbacks. With execute set, they also run once
// fn returns, together with any callbacks they register themselves.
func CaptureOnCommitCallbacks(t testing.TB, ctx context.Context, execute bool, fn func(ctx context.Context)) []func() {
	t.Helper()
	captured, take := orm.CaptureOnCommit(ctx)
	fn(captured)
	callbacks := take()
	if !execute {
		return callbacks
	}
	for next := 0; next < len(callbacks); next++ {
		callbacks[next]()
		callbacks = append(callbacks, take()...)
	}
	return callbacks
}

// Validated is a form or anything else that reports errors by field, the empty
// name standing for errors that belong to no field.
type Validated interface {
	Errors() map[string][]string
}

// AssertFormError checks the errors of a field, like Django's assertFormError.
// Use an empty field name for non-field errors and no messages to require that
// the field has none.
func AssertFormError(t testing.TB, form Validated, field string, messages ...string) {
	t.Helper()
	all := form.Errors()
	if got := all[field]; !slices.Equal(got, messages) {
		t.Errorf("errors of field %q = %q, want %q (all errors: %v)", field, got, messages, all)
	}
}
