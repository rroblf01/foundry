// Package plugins provides a small plugin registry with lifecycle hooks,
// middleware, routes and ordered event hooks.
package plugins

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/rroblf01/foundry/v3/web"
)

// Context is passed to Plugin.Init.
type Context struct {
	Registry *Registry
	Config   map[string]any
}

// Plugin is one application extension.
type Plugin interface {
	Name() string
	Init(*Context) error
}

// Lifecycle is implemented by plugins that need start/stop callbacks.
type Lifecycle interface {
	Start(context.Context) error
	Stop(context.Context) error
}

// Base provides no-op lifecycle methods for embedding.
type Base struct{}

// Start implements Lifecycle.
func (Base) Start(context.Context) error { return nil }

// Stop implements Lifecycle.
func (Base) Stop(context.Context) error { return nil }

// Func adapts functions to Plugin.
type Func struct {
	PluginName string
	InitFunc   func(*Context) error
}

// Name implements Plugin.
func (f Func) Name() string {
	if f.PluginName == "" {
		return "anonymous"
	}
	return f.PluginName
}

// Init implements Plugin.
func (f Func) Init(ctx *Context) error {
	if f.InitFunc != nil {
		return f.InitFunc(ctx)
	}
	return nil
}

// Hook is an ordered event callback.
type Hook func(context.Context, any) error

// Registry stores plugins and their contributions.
type Registry struct {
	mu         sync.RWMutex
	plugins    map[string]Plugin
	order      []string
	middleware []web.Middleware
	patterns   []web.Pattern
	hooks      map[string][]Hook
	started    []Plugin
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{plugins: make(map[string]Plugin), hooks: make(map[string][]Hook)}
}

// Default is the process-wide registry.
var Default = NewRegistry()

// Register adds a plugin. Names must be unique and non-empty.
func (r *Registry) Register(plugin Plugin) error {
	if r == nil {
		return errors.New("plugins: Registry is nil")
	}
	if plugin == nil {
		return errors.New("plugins: plugin is nil")
	}
	name := plugin.Name()
	if name == "" {
		return errors.New("plugins: plugin name is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.plugins == nil {
		r.plugins = make(map[string]Plugin)
	}
	if _, exists := r.plugins[name]; exists {
		return fmt.Errorf("plugins: duplicate plugin %q", name)
	}
	r.plugins[name] = plugin
	r.order = append(r.order, name)
	return nil
}

// Register adds a plugin to the default registry.
func Register(plugin Plugin) error { return Default.Register(plugin) }

// Load initialises registered plugins in registration order. Configs are keyed
// by plugin name.
func (r *Registry) Load(ctx context.Context, configs map[string]map[string]any) error {
	if r == nil {
		return errors.New("plugins: Registry is nil")
	}
	r.mu.RLock()
	order := append([]string(nil), r.order...)
	plugins := make(map[string]Plugin, len(r.plugins))
	for name, plugin := range r.plugins {
		plugins[name] = plugin
	}
	r.mu.RUnlock()
	for _, name := range order {
		plugin := plugins[name]
		if err := plugin.Init(&Context{Registry: r, Config: configs[name]}); err != nil {
			return fmt.Errorf("plugins: init %s: %w", name, err)
		}
	}
	return nil
}

// Start calls Start on plugins that implement Lifecycle, in order.
func (r *Registry) Start(ctx context.Context) error {
	r.mu.RLock()
	order := append([]string(nil), r.order...)
	plugins := make(map[string]Plugin, len(r.plugins))
	for name, plugin := range r.plugins {
		plugins[name] = plugin
	}
	r.mu.RUnlock()
	for _, name := range order {
		lifecycle, ok := plugins[name].(Lifecycle)
		if !ok {
			continue
		}
		if err := lifecycle.Start(ctx); err != nil {
			return fmt.Errorf("plugins: start %s: %w", name, err)
		}
		r.mu.Lock()
		r.started = append(r.started, plugins[name])
		r.mu.Unlock()
	}
	return nil
}

// Stop calls Stop on started plugins in reverse order.
func (r *Registry) Stop(ctx context.Context) error {
	r.mu.Lock()
	started := append([]Plugin(nil), r.started...)
	r.started = nil
	r.mu.Unlock()
	var first error
	for i := len(started) - 1; i >= 0; i-- {
		lifecycle, ok := started[i].(Lifecycle)
		if !ok {
			continue
		}
		if err := lifecycle.Stop(ctx); err != nil && first == nil {
			first = fmt.Errorf("plugins: stop %s: %w", started[i].Name(), err)
		}
	}
	return first
}

// AddMiddleware appends middleware contributed by a plugin.
func (r *Registry) AddMiddleware(middleware ...web.Middleware) {
	r.mu.Lock()
	r.middleware = append(r.middleware, middleware...)
	r.mu.Unlock()
}

// AddRoutes appends routes contributed by a plugin.
func (r *Registry) AddRoutes(patterns ...web.Pattern) {
	r.mu.Lock()
	r.patterns = append(r.patterns, patterns...)
	r.mu.Unlock()
}

// AddHook registers an ordered event hook.
func (r *Registry) AddHook(name string, hook Hook) {
	if hook == nil {
		return
	}
	r.mu.Lock()
	r.hooks[name] = append(r.hooks[name], hook)
	r.mu.Unlock()
}

// RunHook invokes every hook registered under name, stopping at the first
// error.
func (r *Registry) RunHook(ctx context.Context, name string, payload any) error {
	r.mu.RLock()
	hooks := append([]Hook(nil), r.hooks[name]...)
	r.mu.RUnlock()
	for _, hook := range hooks {
		if err := hook(ctx, payload); err != nil {
			return err
		}
	}
	return nil
}

// Middleware returns a copy of the contributed middleware.
func (r *Registry) Middleware() []web.Middleware {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]web.Middleware(nil), r.middleware...)
}

// Patterns returns a copy of the contributed routes.
func (r *Registry) Patterns() []web.Pattern {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]web.Pattern(nil), r.patterns...)
}

// Names returns plugin names in registration order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

// Wrap applies every contributed middleware to handler, outermost first.
func (r *Registry) Wrap(handler http.Handler) http.Handler {
	middleware := r.Middleware()
	for i := len(middleware) - 1; i >= 0; i-- {
		handler = middleware[i](handler)
	}
	return handler
}
