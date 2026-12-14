package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/web"
)

type testPlugin struct {
	Base
	name    string
	events  *[]string
	config  map[string]any
	initErr error
}

func (p *testPlugin) Name() string { return p.name }

func (p *testPlugin) Init(ctx *Context) error {
	*p.events = append(*p.events, "init:"+p.name)
	p.config = ctx.Config
	if p.initErr != nil {
		return p.initErr
	}
	ctx.Registry.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			*p.events = append(*p.events, "middleware:"+p.name)
			next.ServeHTTP(w, r)
		})
	})
	ctx.Registry.AddHook("save", func(context.Context, any) error {
		*p.events = append(*p.events, "hook:"+p.name)
		return nil
	})
	ctx.Registry.AddRoutes(web.Path("/"+p.name+"/", func(http.ResponseWriter, *web.Request) {}))
	return nil
}

func (p *testPlugin) Start(context.Context) error {
	*p.events = append(*p.events, "start:"+p.name)
	return nil
}

func (p *testPlugin) Stop(context.Context) error {
	*p.events = append(*p.events, "stop:"+p.name)
	return nil
}

func TestRegistryLifecycle(t *testing.T) {
	events := []string{}
	registry := NewRegistry()
	first := &testPlugin{name: "first", events: &events}
	second := &testPlugin{name: "second", events: &events}
	if err := registry.Register(first); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(second); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(first); err == nil {
		t.Fatal("duplicate plugin accepted")
	}
	if err := registry.Register(nil); err == nil {
		t.Fatal("nil plugin accepted")
	}
	if err := registry.Register(&testPlugin{events: &events}); err == nil {
		t.Fatal("empty plugin name accepted")
	}
	if names := registry.Names(); len(names) != 2 || names[0] != "first" {
		t.Fatalf("names = %v", names)
	}
	if err := registry.Load(context.Background(), map[string]map[string]any{
		"first": {"port": 1}, "second": {"port": 2},
	}); err != nil {
		t.Fatal(err)
	}
	if first.config["port"] != 1 || second.config["port"] != 2 {
		t.Fatalf("configs = %v %v", first.config, second.config)
	}
	if err := registry.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := registry.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"init:first", "init:second",
		"start:first", "start:second",
		"stop:second", "stop:first",
	}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", events, want)
	}

	events = nil
	handler := registry.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		events = append(events, "handler")
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Join(events, ",") != "middleware:first,middleware:second,handler" {
		t.Fatalf("middleware order = %v", events)
	}
	events = nil
	if err := registry.RunHook(context.Background(), "save", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(events, ",") != "hook:first,hook:second" {
		t.Fatalf("hook order = %v", events)
	}
	if len(registry.Patterns()) != 2 {
		t.Fatalf("patterns = %d", len(registry.Patterns()))
	}
}

func TestRegistryErrors(t *testing.T) {
	events := []string{}
	registry := NewRegistry()
	if err := registry.Register(&testPlugin{name: "bad", events: &events, initErr: errors.New("boom")}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Load(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("init error = %v", err)
	}
	registry = NewRegistry()
	registry.AddHook("event", func(context.Context, any) error { return errors.New("hook failed") })
	registry.AddHook("event", func(context.Context, any) error {
		t.Fatal("second hook ran after failure")
		return nil
	})
	if err := registry.RunHook(context.Background(), "event", nil); err == nil {
		t.Fatal("hook error lost")
	}
	if err := registry.RunHook(context.Background(), "missing", nil); err != nil {
		t.Fatal(err)
	}
	if err := registry.Load(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}
