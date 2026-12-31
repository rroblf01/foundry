package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/templates"
)

var converterPatterns = map[string]string{
	"str":  `[^/]+`,
	"int":  `-?\d+`,
	"slug": `[-a-zA-Z0-9_]+`,
	"uuid": `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`,
	"path": `.+`,
}

// Kwargs passes arguments to Reverse by name, like Django's kwargs:
//
//	router.Reverse("post", web.Kwargs{"pk": 1})
type Kwargs = map[string]any

var converterMu sync.RWMutex

// RegisterConverter adds a path converter, like Django's register_converter.
// pattern is a regular expression matching the whole parameter. Register
// converters before declaring the routes that use them.
func RegisterConverter(kind, pattern string) error {
	if kind == "" || strings.ContainsAny(kind, "<>:/") {
		return fmt.Errorf("web: invalid converter name %q", kind)
	}
	if _, err := regexp.Compile("^(?:" + pattern + ")$"); err != nil {
		return fmt.Errorf("web: converter %q: %w", kind, err)
	}
	converterMu.Lock()
	defer converterMu.Unlock()
	converterPatterns[kind] = pattern
	return nil
}

func converterPattern(kind string) (string, bool) {
	converterMu.RLock()
	defer converterMu.RUnlock()
	pattern, ok := converterPatterns[kind]
	return pattern, ok
}

var uuidConverterRegex = regexp.MustCompile("^" + converterPatterns["uuid"] + "$")

type pathSegment struct {
	literal string
	name    string
	kind    string
}

// Route is one URL pattern.
type Route struct {
	Pattern string
	Name    string
	Handler Handler

	segments []pathSegment
	regex    *regexp.Regexp

	// expression is the regular expression of a RePath route, matched after
	// prefix, which holds what Include added.
	expression string
	prefix     string

	csrfExempt bool
	i18n       *i18nOptions
}

// Pattern is implemented by routes and routers, so routers can be included.
type Pattern interface {
	patterns() []*Route
}

// Path creates a route. Converters use the <int:id> syntax; <name> defaults to
// str.
func Path(pattern string, handler Handler, name ...string) *Route {
	route := &Route{Pattern: pattern, Handler: handler}
	if len(name) > 0 {
		route.Name = name[0]
	}
	return route
}

func (r *Route) patterns() []*Route { return []*Route{r} }

// CSRFExempt turns CSRF verification off for the route, like Django's
// csrf_exempt. The middleware finds the route through Settings.RootHandler or
// SetDefaultRouter; the view must authenticate without cookies.
func (r *Route) CSRFExempt() *Route {
	r.csrfExempt = true
	return r
}

// Include mounts a set of patterns under a prefix. Like Patterns, it panics on
// an invalid pattern.
func Include(prefix string, patterns ...Pattern) *Router {
	router := &Router{}
	for _, pattern := range patterns {
		for _, route := range pattern.patterns() {
			clone := *route
			if route.expression != "" {
				clone.prefix = strings.TrimSuffix(joinPatterns(prefix, route.prefix), "/") + "/"
				clone.Pattern = clone.prefix + strings.TrimPrefix(route.expression, "^")
			} else {
				clone.Pattern = joinPatterns(prefix, route.Pattern)
			}
			if err := router.addRoute(&clone); err != nil {
				panic(err)
			}
		}
	}
	return router
}

func joinPatterns(prefix, pattern string) string {
	prefix = strings.TrimSpace(prefix)
	pattern = strings.TrimSpace(pattern)
	prefix = "/" + strings.TrimPrefix(prefix, "/")
	if pattern == "" {
		return prefix
	}
	if prefix == "/" {
		return "/" + strings.TrimPrefix(pattern, "/")
	}
	return strings.TrimSuffix(prefix, "/") + "/" + strings.TrimPrefix(pattern, "/")
}

// Namespace returns a copy of the router whose route names are prefixed with
// "name:", like Django's application namespaces:
//
//	web.Include("blog/", blogURLs).Namespace("blog") // Reverse("blog:index")
func (r *Router) Namespace(name string) *Router {
	router := &Router{byName: make(map[string]*Route)}
	for _, route := range r.routes {
		clone := *route
		if clone.Name != "" {
			clone.Name = name + ":" + clone.Name
			router.byName[clone.Name] = &clone
		}
		router.routes = append(router.routes, &clone)
	}
	return router
}

// Resolve returns the route that serves path and its captured parameters, like
// django.urls.resolve.
func (r *Router) Resolve(path string) (*Route, map[string]string, bool) {
	route, params, _, ok := r.match(path)
	return route, params, ok
}

// match also reports the language a prefix of I18nPatterns selected.
func (r *Router) match(path string) (*Route, map[string]string, string, bool) {
	var languages languagePaths
	for _, route := range r.routes {
		target, language := path, ""
		if route.i18n != nil {
			var ok bool
			if target, language, ok = languages.strip(path, route.i18n); !ok {
				continue
			}
		}
		if matches := route.regex.FindStringSubmatch(target); matches != nil {
			return route, route.params(matches), language, true
		}
	}
	return nil, nil, "", false
}

func (route *Route) params(matches []string) map[string]string {
	if route.expression != "" {
		return regexParams(route.regex, matches)
	}
	params := make(map[string]string, len(route.segments))
	for _, segment := range route.segments {
		if segment.name != "" {
			params[segment.name] = matches[route.regex.SubexpIndex(segment.name)]
		}
	}
	return params
}

// Router dispatches requests to routes.
type Router struct {
	routes []*Route
	byName map[string]*Route

	// Debug enables detailed panic pages.
	Debug bool

	// NotFound renders 404 responses.
	NotFound Handler

	// Static serves files under a prefix during development.
	Static *StaticServer
}

// Patterns builds a router, panicking on invalid patterns. It is the usual
// way to declare urls.go.
func Patterns(patterns ...Pattern) *Router {
	router, err := NewRouter(patterns...)
	if err != nil {
		panic(err)
	}
	return router
}

// MustRouter is Patterns with an explicit name.
func MustRouter(patterns ...Pattern) *Router { return Patterns(patterns...) }

// NewRouter builds a router and reports invalid patterns.
func NewRouter(patterns ...Pattern) (*Router, error) {
	router := &Router{byName: make(map[string]*Route)}
	for _, pattern := range patterns {
		for _, route := range pattern.patterns() {
			if err := router.addRoute(route); err != nil {
				return nil, err
			}
		}
	}
	return router, nil
}

func (r *Router) addRoute(route *Route) error {
	compile := func() ([]pathSegment, *regexp.Regexp, error) { return compilePattern(route.Pattern) }
	if route.expression != "" {
		compile = func() ([]pathSegment, *regexp.Regexp, error) { return compileRegex(route.prefix, route.expression) }
	}
	segments, regex, err := compile()
	if err != nil {
		return err
	}
	route.segments = segments
	route.regex = regex
	if route.Handler == nil {
		return fmt.Errorf("web: route %q has no handler", route.Pattern)
	}
	if route.Name != "" {
		if r.byName == nil {
			r.byName = make(map[string]*Route)
		}
		if _, exists := r.byName[route.Name]; exists {
			return fmt.Errorf("web: duplicate route name %q", route.Name)
		}
		r.byName[route.Name] = route
	}
	r.routes = append(r.routes, route)
	return nil
}

func compilePattern(pattern string) ([]pathSegment, *regexp.Regexp, error) {
	normalized := "/" + strings.TrimPrefix(strings.TrimSpace(pattern), "/")
	var segments []pathSegment
	var regex strings.Builder
	regex.WriteString("^")
	rest := normalized
	for len(rest) > 0 {
		start := strings.IndexByte(rest, '<')
		if start < 0 {
			segments = append(segments, pathSegment{literal: rest})
			regex.WriteString(regexp.QuoteMeta(rest))
			break
		}
		if start > 0 {
			segments = append(segments, pathSegment{literal: rest[:start]})
			regex.WriteString(regexp.QuoteMeta(rest[:start]))
		}
		end := strings.IndexByte(rest[start:], '>')
		if end < 0 {
			return nil, nil, fmt.Errorf("web: unterminated converter in %q", pattern)
		}
		end += start
		content := rest[start+1 : end]
		kind, name := "str", content
		if index := strings.IndexByte(content, ':'); index >= 0 {
			kind = content[:index]
			name = content[index+1:]
		}
		if name == "" {
			return nil, nil, fmt.Errorf("web: converter without a name in %q", pattern)
		}
		expression, ok := converterPattern(kind)
		if !ok {
			return nil, nil, fmt.Errorf("web: unknown converter %q", kind)
		}
		segments = append(segments, pathSegment{name: name, kind: kind})
		fmt.Fprintf(&regex, "(?P<%s>%s)", name, expression)
		rest = rest[end+1:]
	}
	regex.WriteString("$")
	compiled, err := regexp.Compile(regex.String())
	if err != nil {
		return nil, nil, fmt.Errorf("web: compile %q: %w", pattern, err)
	}
	return segments, compiled, nil
}

func (r *Router) patterns() []*Route { return r.routes }

// Routes returns the registered routes.
func (r *Router) Routes() []*Route { return append([]*Route(nil), r.routes...) }

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	if r.Static != nil && r.Static.matches(request.URL.Path) {
		r.Static.ServeHTTP(w, request)
		return
	}
	recorder := acquireResponseRecorder(w)
	defer releaseResponseRecorder(recorder)
	route, params, language, ok := r.match(request.URL.Path)
	if !ok {
		if target, found := r.languageRedirect(request); found {
			http.Redirect(recorder, request, target, http.StatusFound)
			return
		}
		r.call(WrapResponseWriterFor(recorder, w), recorder, &Request{Request: request, Params: map[string]string{}}, r.notFound())
		return
	}
	if language != "" {
		recorder.Header().Set("Content-Language", language)
		request = request.WithContext(i18n.WithLocale(request.Context(), language))
	}
	found := &Request{Request: request, Params: params, URLName: route.Name}
	if r.applyViewHooks(recorder, request, route, params) {
		return
	}
	r.call(WrapResponseWriterFor(recorder, w), recorder, found, route.Handler)
}

func (r *Router) applyViewHooks(w http.ResponseWriter, request *http.Request, route *Route, params map[string]string) bool {
	hooks := hooksFrom(request.Context())
	if len(hooks) == 0 {
		return false
	}
	info := ViewInfo{Handler: route.Handler, Params: params, Route: route}
	for _, hook := range hooks {
		if hook.View == nil {
			continue
		}
		if response := hook.View(request, info); response != nil {
			response.FlushTo(w)
			return true
		}
	}
	return false
}

func (r *Router) call(w http.ResponseWriter, recorder *responseRecorder, request *Request, handler Handler) {
	defer func() {
		if recovered := recover(); recovered != nil {
			// Aborting a response on purpose is not an error.
			if recovered != http.ErrAbortHandler {
				ReportServerError(request.Request, fmt.Errorf("panic: %v", recovered))
			}
			if recorder.wrote {
				return
			}
			if r.Debug {
				debugPanic(recorder, request, recovered)
				return
			}
			serverError(recorder, request, fmt.Errorf("%v", recovered), false)
		}
	}()
	handler(w, request)
}

func (r *Router) notFound() Handler {
	if r.NotFound != nil {
		return r.NotFound
	}
	return NotFound
}

// Reverse builds a URL from a route name and its converter arguments, given
// either in order or as a single Kwargs. Routes of I18nPatterns get the prefix
// of the default language; use ReverseContext for the active one.
func (r *Router) Reverse(name string, args ...any) (string, error) {
	return r.ReverseLanguage("", name, args...)
}

// ReverseContext is Reverse in the language of ctx.
func (r *Router) ReverseContext(ctx context.Context, name string, args ...any) (string, error) {
	language, _ := i18n.ActiveLocale(ctx)
	return r.ReverseLanguage(language, name, args...)
}

// ReverseLanguage is Reverse with the prefix of the given language.
func (r *Router) ReverseLanguage(language, name string, args ...any) (string, error) {
	route, ok := r.byName[name]
	if !ok {
		return "", fmt.Errorf("web: no route named %q", name)
	}
	if route.expression != "" {
		target, err := route.reverseRegex(args)
		if err != nil {
			return "", fmt.Errorf("web: route %q: %w", name, err)
		}
		return route.localizedPath(language, target), nil
	}
	if len(args) == 1 {
		if kwargs, ok := args[0].(Kwargs); ok {
			args = nil
			for _, segment := range route.segments {
				if segment.name == "" {
					continue
				}
				value, ok := kwargs[segment.name]
				if !ok {
					return "", fmt.Errorf("web: route %q needs argument %q", name, segment.name)
				}
				args = append(args, value)
			}
			if len(args) != len(kwargs) {
				return "", fmt.Errorf("web: route %q got unknown keyword arguments", name)
			}
		}
	}
	argIndex := 0
	var builder strings.Builder
	for _, segment := range route.segments {
		if segment.name == "" {
			builder.WriteString(segment.literal)
			continue
		}
		if argIndex >= len(args) {
			return "", fmt.Errorf("web: route %q needs more arguments", name)
		}
		value, err := formatConverter(segment.kind, args[argIndex])
		if err != nil {
			return "", fmt.Errorf("web: route %q parameter %q: %w", name, segment.name, err)
		}
		builder.WriteString(value)
		argIndex++
	}
	if argIndex != len(args) {
		return "", fmt.Errorf("web: route %q got %d arguments, uses %d", name, len(args), argIndex)
	}
	return route.localizedPath(language, builder.String()), nil
}

func formatConverter(kind string, value any) (string, error) {
	switch kind {
	case "int":
		switch typed := value.(type) {
		case int:
			return strconv.Itoa(typed), nil
		case int64:
			return strconv.FormatInt(typed, 10), nil
		case int32:
			return strconv.FormatInt(int64(typed), 10), nil
		case uint64:
			return strconv.FormatUint(typed, 10), nil
		case string:
			if _, err := strconv.ParseInt(typed, 10, 64); err != nil {
				return "", fmt.Errorf("%q is not an integer", typed)
			}
			return typed, nil
		}
		return "", fmt.Errorf("%v is not an integer", value)
	case "uuid":
		text := valueString(value)
		if !uuidConverterRegex.MatchString(text) {
			return "", fmt.Errorf("%q is not a UUID", text)
		}
		return text, nil
	case "slug":
		text := valueString(value)
		if !isSlug(text) {
			return "", fmt.Errorf("%q is not a slug", text)
		}
		return text, nil
	case "path":
		text := fmt.Sprint(value)
		parts := strings.Split(text, "/")
		for i, part := range parts {
			parts[i] = url.PathEscape(part)
		}
		return strings.Join(parts, "/"), nil
	default:
		text := valueString(value)
		if kind != "str" {
			pattern, _ := converterPattern(kind)
			if matched, err := regexp.MatchString("^(?:"+pattern+")$", text); err != nil || !matched {
				return "", fmt.Errorf("%q does not match converter %q", text, kind)
			}
		}
		return url.PathEscape(text), nil
	}
}

// valueString formats converter arguments without the overhead of fmt.Sprint
// for the common string and integer types.
func valueString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	}
	return fmt.Sprint(value)
}

// isSlug matches ^[-a-zA-Z0-9_]+$ without compiling a regexp per call.
func isSlug(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

// SetURLResolver wires the router into a template engine's {% url %} tag.
func (r *Router) SetURLResolver(engine *templates.Engine) {
	if engine != nil {
		engine.URLResolver = r.Reverse
		engine.LocalizedURLResolver = nil
		if slices.ContainsFunc(r.routes, func(route *Route) bool { return route.i18n != nil }) {
			engine.LocalizedURLResolver = r.ReverseLanguage
		}
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

var responseRecorderPool = sync.Pool{New: func() any { return &responseRecorder{} }}

func acquireResponseRecorder(w http.ResponseWriter) *responseRecorder {
	recorder := responseRecorderPool.Get().(*responseRecorder)
	recorder.ResponseWriter = w
	recorder.status = 0
	recorder.wrote = false
	return recorder
}

func releaseResponseRecorder(recorder *responseRecorder) {
	if recorder == nil {
		return
	}
	recorder.ResponseWriter = nil
	recorder.status = 0
	recorder.wrote = false
	responseRecorderPool.Put(recorder)
}

func (r *responseRecorder) WriteHeader(status int) {
	if r.wrote {
		return
	}
	r.status = status
	r.wrote = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(data []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(data)
}

// Flush forwards flushes to the underlying writer for streaming responses.
func (r *responseRecorder) Flush() {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// ReadFrom streams a reader through Write so status and headers stay tracked.
func (r *responseRecorder) ReadFrom(reader io.Reader) (int64, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	if source, ok := r.ResponseWriter.(io.ReaderFrom); ok {
		return source.ReadFrom(reader)
	}
	return io.Copy(writerOnly{r}, reader)
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

type writerOnly struct{ io.Writer }
