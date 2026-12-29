package templates

import (
	stdcontext "context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestFragmentCacheTagHitInvalidateAndAutoescape(t *testing.T) {
	engine := New()
	engine.FragmentCache = cache.NewLocMemCache("")
	engine.FragmentCachePrefix = "test-fragments"
	tmpl, err := engine.Parse("card.html", `{% cache "card:"|add:key 60 "cards" %}<article>{{ value }}</article>{% endcache %}`)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := tmpl.Render(&out, D{"key": "1", "value": "<b>first</b>"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "<article>&lt;b&gt;first&lt;/b&gt;</article>" {
		t.Fatalf("first render = %q", out.String())
	}
	out.Reset()
	if err := tmpl.Render(&out, D{"key": "1", "value": "second"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "<article>&lt;b&gt;first&lt;/b&gt;</article>" {
		t.Fatalf("cached render = %q", out.String())
	}
	out.Reset()
	if err := tmpl.Render(&out, D{"key": "2", "value": "other"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "<article>other</article>" {
		t.Fatalf("different key render = %q", out.String())
	}
	if err := engine.InvalidateFragmentTag(stdcontext.Background(), "cards"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := tmpl.Render(&out, D{"key": "1", "value": "third"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "<article>third</article>" {
		t.Fatalf("render after invalidation = %q", out.String())
	}
}

func TestFragmentCacheDisabledAndErrors(t *testing.T) {
	engine := New()
	tmpl, err := engine.Parse("plain.html", `{% cache "key" 60 %}live {{ value }}{% endcache %}`)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := tmpl.Render(&out, D{"value": "one"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := tmpl.Render(&out, D{"value": "two"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "live two" {
		t.Fatalf("disabled cache render = %q", out.String())
	}
	for _, source := range []string{
		`{% cache "key" %}{% endcache %}`,
		`{% cache "key" 60 %}missing end`,
		`{% cache "key" 0 %}{% endcache %}`,
	} {
		if _, err := engine.Parse("bad.html", source); err == nil && source != `{% cache "key" 0 %}{% endcache %}` {
			t.Fatalf("source %q unexpectedly parsed", source)
		}
	}
	engine.FragmentCache = cache.NewLocMemCache("")
	tmpl, err = engine.Parse("zero.html", `{% cache "key" 0 %}x{% endcache %}`)
	if err == nil {
		if err := tmpl.Render(&out, D{}); err == nil {
			t.Fatal("zero timeout rendered without error")
		}
	}
	if err := engine.InvalidateFragmentTag(stdcontext.Background(), ""); err == nil {
		t.Fatal("empty tag accepted")
	}
	var nilEngine *Engine
	if err := nilEngine.InvalidateFragmentTag(stdcontext.Background(), "x"); err == nil {
		t.Fatal("nil engine accepted")
	}
}

func TestFragmentCacheSingleflight(t *testing.T) {
	engine := New()
	engine.FragmentCache = cache.NewLocMemCache("")
	var calls atomic.Int64
	engine.RegisterTag("tick", func([]any, D) (any, error) {
		return calls.Add(1), nil
	})
	tmpl, err := engine.Parse("sf.html", `{% cache "shared" "1m" %}{% tick %}{% endcache %}`)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 24
	var wg sync.WaitGroup
	outputs := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out strings.Builder
			errs[i] = tmpl.Render(&out, D{})
			outputs[i] = out.String()
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d error = %v", i, errs[i])
		}
		if outputs[i] != "1" {
			t.Fatalf("worker %d output = %q, want 1", i, outputs[i])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("render calls = %d, want 1", calls.Load())
	}
}
