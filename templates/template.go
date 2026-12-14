package templates

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v2/apps"
)

// D is a template context.
type D map[string]any

// Engine loads, caches and renders templates from filesystem directories and,
// optionally, from every installed application's templates directory.
type Engine struct {
	// Dirs are the template roots, searched in order.
	Dirs []string

	// AppDirs enables <app>/templates discovery through the app registry.
	AppDirs bool

	// Debug keeps template errors verbose.
	Debug bool

	// URLResolver resolves {% url "name" args %} tags.
	URLResolver func(name string, args ...any) (string, error)

	// CSRFToken returns the token rendered by {% csrf_token %}.
	CSRFToken func() string

	// Translate localizes {% trans %} tags and the trans filter. When nil,
	// message ids are rendered unchanged.
	Translate func(msgid string) string

	mu    sync.RWMutex
	cache map[string]*Template
}

// New returns an engine rooted at the given directories.
func New(dirs ...string) *Engine {
	return &Engine{Dirs: dirs, cache: make(map[string]*Template)}
}

// Template is a parsed template.
type Template struct {
	engine  *Engine
	name    string
	nodes   []node
	blocks  map[string]*blockNode
	extends string
}

// Name returns the template name.
func (t *Template) Name() string { return t.name }

// Parse compiles and caches a template from source.
func (e *Engine) Parse(name, source string) (*Template, error) {
	template, err := parseSource(e, name, source)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.cache == nil {
		e.cache = make(map[string]*Template)
	}
	e.cache[name] = template
	e.mu.Unlock()
	return template, nil
}

// Load reads a template from disk and caches it.
func (e *Engine) Load(name string) (*Template, error) {
	name = filepath.Clean(strings.TrimPrefix(name, "/"))
	if name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("templates: invalid template name %q", name)
	}
	e.mu.RLock()
	cached, ok := e.cache[name]
	e.mu.RUnlock()
	if ok {
		return cached, nil
	}
	roots := append([]string(nil), e.Dirs...)
	if e.AppDirs {
		for _, app := range apps.All() {
			if app.Path != "" {
				roots = append(roots, filepath.Join(app.Path, "templates"))
			}
		}
	}
	for _, root := range roots {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		return e.Parse(name, string(data))
	}
	return nil, fmt.Errorf("templates: template %q not found", name)
}

// Render loads and renders a template.
func (e *Engine) Render(w io.Writer, name string, data D) error {
	template, err := e.Load(name)
	if err != nil {
		return err
	}
	return template.Render(w, data)
}

// RenderString compiles and renders source in one call.
func (e *Engine) RenderString(w io.Writer, name, source string, data D) error {
	template, err := e.Parse(name, source)
	if err != nil {
		return err
	}
	return template.Render(w, data)
}

// Render writes the template with the given context.
func (t *Template) Render(w io.Writer, data D) error {
	state := &renderState{engine: t.engine, autoescape: true}
	return t.render(state, &context{data: data}, w)
}

func (t *Template) render(state *renderState, ctx *context, w io.Writer) error {
	if t.extends != "" {
		overrides := cloneOverrides(state.overrides)
		for name, block := range t.blocks {
			overrides[name] = appendBlockUnique(overrides[name], block)
		}
		state.overrides = overrides
		parent, err := t.engine.Load(t.extends)
		if err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
		return parent.render(state, ctx, w)
	}
	for _, item := range t.nodes {
		if err := renderNode(item, state, ctx, w); err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
	}
	return nil
}

type context struct {
	data   map[string]any
	parent *context
}

func (c *context) get(name string) (any, bool) {
	for current := c; current != nil; current = current.parent {
		if value, ok := current.data[name]; ok {
			return value, true
		}
	}
	return nil, false
}

func (c *context) child(data map[string]any) *context {
	return &context{data: data, parent: c}
}

type blockFrame struct {
	chain []*blockNode
	index int
}

type renderState struct {
	engine     *Engine
	autoescape bool
	overrides  map[string][]*blockNode
	frames     []blockFrame
}

func cloneOverrides(input map[string][]*blockNode) map[string][]*blockNode {
	out := make(map[string][]*blockNode, len(input))
	for key, value := range input {
		out[key] = append([]*blockNode(nil), value...)
	}
	return out
}

func appendBlockUnique(chain []*blockNode, block *blockNode) []*blockNode {
	for _, existing := range chain {
		if existing == block {
			return chain
		}
	}
	return append(chain, block)
}
