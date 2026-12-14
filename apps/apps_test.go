package apps

import (
	"errors"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
)

func TestDefaultLabel(t *testing.T) {
	tests := map[string]string{
		"github.com/acme/blog":    "blog",
		"github.com/acme/my-blog": "my_blog",
		"example.com/Blog":        "blog",
		"example.com/123app":      "app_123app",
		"blog":                    "blog",
		"example.com/a.b":         "a_b",
		"example.com/___":         "app",
	}
	for name, want := range tests {
		if got := DefaultLabel(name); got != want {
			t.Errorf("DefaultLabel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestRegisterAndLookup(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	if err := Register(Config{Name: "github.com/acme/blog", VerboseName: "Blog"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := Register(Config{Name: "github.com/acme/blog"}); err != nil {
		t.Fatalf("re-registering the same app failed: %v", err)
	}

	cfg, ok := Get("blog")
	if !ok {
		t.Fatal("Get(blog) not found")
	}
	if cfg.VerboseName != "Blog" {
		t.Errorf("VerboseName = %q, want Blog", cfg.VerboseName)
	}
	if _, ok := ByName("github.com/acme/blog"); !ok {
		t.Error("ByName did not find the application")
	}
}

func TestRegisterDuplicateLabel(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	if err := Register(Config{Name: "github.com/acme/blog"}); err != nil {
		t.Fatal(err)
	}
	err := Register(Config{Name: "github.com/other/blog"})
	if !errors.Is(err, errs.ErrImproperlyConfigured) {
		t.Fatalf("expected ErrImproperlyConfigured, got %v", err)
	}
}

func TestRegisterInvalidLabel(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	for _, label := range []string{"Blog", "with space", "9lives", "dash-label"} {
		err := Register(Config{Name: "github.com/acme/blog", Label: label})
		if !errors.Is(err, errs.ErrImproperlyConfigured) {
			t.Errorf("label %q: expected ErrImproperlyConfigured, got %v", label, err)
		}
	}
}

func TestRegisterRequiresName(t *testing.T) {
	err := Register(Config{})
	if !errors.Is(err, errs.ErrImproperlyConfigured) {
		t.Fatalf("expected ErrImproperlyConfigured, got %v", err)
	}
}

func TestAllIsSortedByLabel(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	for _, name := range []string{"example.com/zeta", "example.com/alpha", "example.com/mike"} {
		if err := Register(Config{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	all := All()
	if len(all) != 3 {
		t.Fatalf("len(All()) = %d, want 3", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Label > all[i].Label {
			t.Fatalf("All() is not sorted: %v", all)
		}
	}
}
