package testcase

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestOverrideSettingsRestores(t *testing.T) {
	before, _ := conf.Lookup()
	t.Run("changed", func(t *testing.T) {
		OverrideSettings(t, func(s *conf.Settings) {
			s.Debug = true
			s.SecretKey = "override-secret-key-for-tests-0123456789"
			s.AllowedHosts = []string{"override.test"}
		})
		if !conf.Get().Debug || conf.Get().AllowedHosts[0] != "override.test" {
			t.Fatal("settings were not overridden")
		}
	})
	if after, _ := conf.Lookup(); after != before {
		t.Fatal("settings were not restored")
	}
}

func TestCaptureOnCommitCallbacks(t *testing.T) {
	env := New(t, WithoutSchema())
	var ran []string
	register := func(ctx context.Context) {
		orm.OnCommit(ctx, func() { ran = append(ran, "outside") })
		if err := orm.Atomic(ctx, func(ctx context.Context) error {
			orm.OnCommit(ctx, func() { ran = append(ran, "committed") })
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		_ = orm.Atomic(ctx, func(ctx context.Context) error {
			orm.OnCommit(ctx, func() { ran = append(ran, "rolled back") })
			return errors.New("no")
		})
	}
	callbacks := CaptureOnCommitCallbacks(t, env.Ctx, false, register)
	if len(callbacks) != 2 || len(ran) != 0 {
		t.Fatalf("callbacks = %d, ran = %v", len(callbacks), ran)
	}
	CaptureOnCommitCallbacks(t, env.Ctx, true, register)
	if want := []string{"outside", "committed"}; !slices.Equal(ran, want) {
		t.Fatalf("ran = %v", ran)
	}
	env.Transaction(t, func(ctx context.Context) {
		if got := CaptureOnCommitCallbacks(t, ctx, false, register); len(got) != 2 {
			t.Errorf("inside a transaction: %d callbacks", len(got))
		}
	})
}

func TestAssertFormError(t *testing.T) {
	form := forms.New(forms.Text("name", forms.Required())).Bind(map[string][]string{})
	AssertFormError(t, form, "name", "This field is required.")
	AssertFormError(t, form, "")
}
