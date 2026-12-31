package templates

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/cache"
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
	// LocalizedURLResolver, when set, resolves {% url %} in the language of
	// the render. web.Router.SetURLResolver sets it for I18nPatterns.
	LocalizedURLResolver func(language, name string, args ...any) (string, error)

	// CSRFToken returns the token rendered by {% csrf_token %}.
	CSRFToken func() string

	// Translate localizes {% trans %} tags and the trans filter. When nil,
	// message ids are rendered unchanged.
	Translate func(msgid string) string
	// TranslatePlural localizes {% blocktranslate count %} blocks. When nil, the
	// plural form is used for any count other than one.
	TranslatePlural func(msgid, plural string, n int) string

	// MediaURL is what {% get_media_prefix %} writes. It defaults to "/media/".
	MediaURL string

	// StaticURL prefixes {% static "path" %}. It defaults to "/static/".
	StaticURL string
	// StaticManifest maps original static paths to hashed names.
	StaticManifest map[string]string

	// ContextProcessors add values to every RenderRequest call. Request data
	// wins over processor output when keys collide.
	ContextProcessors []ContextProcessor

	// FragmentCache enables the {% cache key timeout [tags...] %} block tag.
	// Nil disables fragment caching and renders the block normally.
	FragmentCache cache.Cache
	// FragmentCachePrefix namespaces fragment keys and tags. It defaults to
	// "foundry:template".
	FragmentCachePrefix string

	mu         sync.RWMutex
	cache      map[string]*Template
	tags       map[string]TagFunc
	filters    map[string]FilterFunc
	libraries  map[string]Library
	renderPool sync.Pool

	statsEnabled atomic.Bool
	statsMu      sync.Mutex
	stats        map[string]TemplateStats

	fragmentMu      sync.Mutex
	fragmentFlights map[string]*fragmentFlight
}

// TemplateStats summarises renders of one template while stats are enabled.
type TemplateStats struct {
	Renders       uint64        `json:"renders"`
	TotalDuration time.Duration `json:"totalDuration"`
	TotalAllocs   uint64        `json:"totalAllocs"`
	LastDuration  time.Duration `json:"lastDuration"`
}

// Library groups custom tags and filters that templates import with
// {% load name %}.
type Library struct {
	Tags    map[string]TagFunc
	Filters map[string]FilterFunc
}

// TagFunc implements a custom {% name %} tag. It receives the evaluated
// arguments and a snapshot of the render context. The returned string is
// escaped unless it is wrapped in SafeString.
type TagFunc func(args []any, data D) (any, error)

// Kwargs holds the name=value arguments of a custom tag. When a tag is used
// with any, it is passed as the last element of args.
type Kwargs map[string]any

// FilterFunc implements a custom |name filter. It receives the input value
// and the evaluated filter arguments.
type FilterFunc func(value any, args []any) (any, error)

// ContextProcessor derives template values from the current HTTP request.
type ContextProcessor func(*http.Request) D

var globalProcessors struct {
	sync.RWMutex
	list []ContextProcessor
}

// RegisterContextProcessor adds a processor that every engine runs before its
// own ContextProcessors. Contrib apps use it to publish values such as "user".
func RegisterContextProcessor(processor ContextProcessor) {
	globalProcessors.Lock()
	defer globalProcessors.Unlock()
	globalProcessors.list = append(globalProcessors.list, processor)
}

// RegisterTag adds a custom inline tag. Register tags before parsing
// templates; parsed templates keep the function they were compiled with.
func (e *Engine) RegisterTag(name string, fn TagFunc) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || fn == nil {
		return
	}
	e.mu.Lock()
	if e.tags == nil {
		e.tags = make(map[string]TagFunc)
	}
	e.tags[name] = fn
	e.mu.Unlock()
}

// RegisterFilter adds a custom template filter.
func (e *Engine) RegisterFilter(name string, fn FilterFunc) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || fn == nil {
		return
	}
	e.mu.Lock()
	if e.filters == nil {
		e.filters = make(map[string]FilterFunc)
	}
	e.filters[name] = fn
	e.mu.Unlock()
}

func (e *Engine) customTag(name string) (TagFunc, bool) {
	e.mu.RLock()
	fn, ok := e.tags[strings.ToLower(name)]
	e.mu.RUnlock()
	return fn, ok
}

func (e *Engine) customFilter(name string) (FilterFunc, bool) {
	return e.customFilterLower(strings.ToLower(name))
}

func (e *Engine) customFilterLower(name string) (FilterFunc, bool) {
	e.mu.RLock()
	fn, ok := e.filters[name]
	e.mu.RUnlock()
	return fn, ok
}

// RegisterLibrary stores named tags/filters for {% load %}.
func (e *Engine) RegisterLibrary(name string, library Library) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	normalized := Library{Tags: make(map[string]TagFunc), Filters: make(map[string]FilterFunc)}
	for tag, fn := range library.Tags {
		if fn != nil {
			normalized.Tags[strings.ToLower(strings.TrimSpace(tag))] = fn
		}
	}
	for filter, fn := range library.Filters {
		if fn != nil {
			normalized.Filters[strings.ToLower(strings.TrimSpace(filter))] = fn
		}
	}
	e.mu.Lock()
	if e.libraries == nil {
		e.libraries = make(map[string]Library)
	}
	e.libraries[name] = normalized
	e.mu.Unlock()
}

func (e *Engine) library(name string) (Library, bool) {
	e.mu.RLock()
	library, ok := e.libraries[name]
	e.mu.RUnlock()
	return library, ok
}

// SafeString marks template output as already escaped.
func SafeString(value string) safeString { return safeString(value) }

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
	tags    map[string]TagFunc
	filters map[string]FilterFunc
	// partials are the {% partialdef %} bodies by name.
	partials map[string][]node
}

// Name returns the template name.
func (t *Template) Name() string { return t.name }

// EnableTemplateStats toggles per-template render timing and allocation
// counters. Stats are disabled by default because enabled renders read
// runtime.MemStats.
func (e *Engine) EnableTemplateStats(enabled bool) {
	if e == nil {
		return
	}
	e.statsEnabled.Store(enabled)
}

// Stats returns a snapshot of per-template render counters. It can be passed
// directly to observability.StatsOptions.Extra or a Stats provider.
func (e *Engine) Stats() map[string]TemplateStats {
	if e == nil {
		return nil
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	out := make(map[string]TemplateStats, len(e.stats))
	for name, stats := range e.stats {
		out[name] = stats
	}
	return out
}

// ResetTemplateStats clears per-template counters.
func (e *Engine) ResetTemplateStats() {
	if e == nil {
		return
	}
	e.statsMu.Lock()
	e.stats = nil
	e.statsMu.Unlock()
}

func (e *Engine) recordTemplateStats(name string, duration time.Duration, allocs uint64) {
	e.statsMu.Lock()
	if e.stats == nil {
		e.stats = make(map[string]TemplateStats)
	}
	stats := e.stats[name]
	stats.Renders++
	stats.TotalDuration += duration
	stats.TotalAllocs += allocs
	stats.LastDuration = duration
	e.stats[name] = stats
	e.statsMu.Unlock()
}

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

// Load reads a template from disk and caches it. A name such as
// "list.html#row" loads only the partial "row" of list.html.
func (e *Engine) Load(name string) (*Template, error) {
	if base, partial, ok := strings.Cut(name, "#"); ok {
		template, err := e.Load(base)
		if err != nil {
			return nil, err
		}
		body, ok := template.partials[partial]
		if !ok {
			return nil, fmt.Errorf("templates: template %q has no partial %q", base, partial)
		}
		return &Template{
			engine: e, name: name, nodes: body,
			tags: template.tags, filters: template.filters, partials: template.partials,
		}, nil
	}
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

// RenderRequest renders a template after running the configured context
// processors against req.
func (e *Engine) RenderRequest(w io.Writer, name string, data D, req *http.Request) error {
	globalProcessors.RLock()
	global := globalProcessors.list
	globalProcessors.RUnlock()
	if len(global)+len(e.ContextProcessors) > 0 {
		merged := make(D, len(data)+len(global)+len(e.ContextProcessors))
		for _, processor := range append(global[:len(global):len(global)], e.ContextProcessors...) {
			for key, value := range processor(req) {
				merged[key] = value
			}
		}
		for key, value := range data {
			merged[key] = value
		}
		data = merged
	}
	template, err := e.Load(name)
	if err != nil {
		return err
	}
	return template.renderObserved(w, data, req, renderObserver(req))
}

// Render writes the template with the given context.
func (t *Template) Render(w io.Writer, data D) error {
	return t.renderObserved(w, data, nil, nil)
}

func (t *Template) renderObserved(w io.Writer, data D, req *http.Request, observe func(string)) error {
	if t.engine != nil && t.engine.statsEnabled.Load() {
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		err := t.renderWithState(w, data, req, observe)
		duration := time.Since(start)
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		allocs := uint64(0)
		if after.Mallocs > before.Mallocs {
			allocs = after.Mallocs - before.Mallocs
		}
		t.engine.recordTemplateStats(t.name, duration, allocs)
		return err
	}
	return t.renderWithState(w, data, req, observe)
}

func (t *Template) renderWithState(w io.Writer, data D, req *http.Request, observe func(string)) error {
	state := t.engine.acquireRenderState()
	state.observe = observe
	state.request = req
	defer t.engine.releaseRenderState(state)
	return t.render(state, &context{data: data}, w)
}

func (e *Engine) acquireRenderState() *renderState {
	if value := e.renderPool.Get(); value != nil {
		state := value.(*renderState)
		state.engine = e
		state.autoescape = true
		state.filters = nil
		state.overrides = nil
		state.partials, state.inherited, state.partialDepth = nil, nil, 0
		state.request, state.language, state.zone = nil, "", nil
		state.localize, state.noLocaltime = localizeDefault, false
		if state.frames != nil {
			clear(state.frames)
			state.frames = state.frames[:0]
		}
		if state.cycles != nil {
			clear(state.cycles)
		}
		if state.ifchanged != nil {
			clear(state.ifchanged)
		}
		return state
	}
	return &renderState{engine: e, autoescape: true}
}

func (e *Engine) releaseRenderState(state *renderState) {
	if state == nil || e == nil {
		return
	}
	state.engine = nil
	state.observe = nil
	state.filters = nil
	state.overrides = nil
	state.partials, state.inherited = nil, nil
	state.request, state.zone = nil, nil
	if state.frames != nil {
		clear(state.frames)
		state.frames = state.frames[:0]
	}
	if state.cycles != nil {
		clear(state.cycles)
	}
	if state.ifchanged != nil {
		clear(state.ifchanged)
	}
	e.renderPool.Put(state)
}

func (t *Template) render(state *renderState, ctx *context, w io.Writer) error {
	previousFilters, previousPartials := state.filters, state.partials
	state.filters = t.filters
	// Partials of an extending template win over those of its parents.
	state.partials = t.partials
	if len(state.inherited) > 0 {
		merged := make(map[string][]node, len(t.partials)+len(state.inherited))
		for name, body := range t.partials {
			merged[name] = body
		}
		for name, body := range state.inherited {
			merged[name] = body
		}
		state.partials = merged
		state.inherited = nil
	}
	defer func() { state.filters, state.partials = previousFilters, previousPartials }()
	if state.observe != nil {
		state.observe(t.name)
	}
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
		state.inherited = state.partials
		return parent.render(state, ctx, w)
	}
	for _, item := range t.nodes {
		if err := renderNode(item, state, ctx, w); err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
	}
	return nil
}

// Lazy is a context value computed only when a template reads it, through Get.
// Custom tags receive the whole context, so they are given Peek, which must not
// have side effects (Get is used when Peek is nil).
type Lazy struct {
	Get  func() any
	Peek func() any
}

type context struct {
	data   map[string]any
	parent *context
}

func (c *context) get(name string) (any, bool) {
	for current := c; current != nil; current = current.parent {
		if value, ok := current.data[name]; ok {
			if lazy, ok := value.(Lazy); ok {
				return lazy.Get(), true
			}
			return value, true
		}
	}
	return nil, false
}

func (c *context) child(data map[string]any) *context {
	return &context{data: data, parent: c}
}

func (c *context) set(name string, value any) {
	if c.data == nil {
		c.data = make(map[string]any)
	}
	c.data[name] = value
}

func (c *context) flatten() D {
	var chain []*context
	for current := c; current != nil; current = current.parent {
		chain = append(chain, current)
	}
	out := make(D)
	for i := len(chain) - 1; i >= 0; i-- {
		for key, value := range chain[i].data {
			if lazy, ok := value.(Lazy); ok {
				if lazy.Peek != nil {
					value = lazy.Peek()
				} else {
					value = lazy.Get()
				}
			}
			out[key] = value
		}
	}
	return out
}

type blockFrame struct {
	chain []*blockNode
	index int
}

type renderState struct {
	engine     *Engine
	filters    map[string]FilterFunc
	autoescape bool
	overrides  map[string][]*blockNode
	frames     []blockFrame
	cycles     map[*cycleNode]int
	ifchanged  map[*ifChangedNode]string
	observe    func(string)
	partials   map[string][]node
	// inherited carries the partials of extending templates to the parent.
	inherited    map[string][]node
	partialDepth int
	// request, language and zone select the localization of the render.
	request     *http.Request
	language    string
	zone        *time.Location
	localize    localizeMode
	noLocaltime bool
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
