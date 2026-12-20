package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/web"
)

// Router registers ViewSets and builds their URL patterns.
type Router struct {
	Prefix string
	// Version, when set, is inserted between Prefix and each registered path
	// (for example "v1" gives /api/v1/posts/).
	Version  string
	patterns []web.Pattern
	routes   []routeInfo
}

type routeInfo struct {
	Path      string
	Model     string
	Version   string
	Fields    []FieldInfo
	Search    []string
	Filters   []string
	Ordering  []string
	Protected bool
}

// NewRouter returns a router. Prefix is prepended to every registered path,
// e.g. NewRouter("api") registers api/posts/.
func NewRouter(prefix string) *Router {
	return &Router{Prefix: strings.Trim(prefix, "/")}
}

// Register adds collection and detail routes for a ViewSet using
// Router.Version when configured.
func (r *Router) Register[T any](path string, viewset *ViewSet[T]) error {
	return r.register(r.Version, path, viewset)
}

// RegisterVersion adds routes under an explicit version segment, for example
// RegisterVersion("v2", "posts", viewset) serving /api/v2/posts/.
func (r *Router) RegisterVersion[T any](version, path string, viewset *ViewSet[T]) error {
	return r.register(version, path, viewset)
}

func withVersionHeader(version string, handler web.Handler) web.Handler {
	if version == "" {
		return handler
	}
	return func(w http.ResponseWriter, req *web.Request) {
		w.Header().Set("X-API-Version", version)
		handler(w, req)
	}
}

func (r *Router) register[T any](version, path string, viewset *ViewSet[T]) error {
	if viewset == nil || viewset.Serializer == nil {
		return fmt.Errorf("api: Register %q needs a ViewSet with a Serializer", path)
	}
	if strings.Trim(path, "/") == "" {
		return fmt.Errorf("api: Register needs a non-empty path")
	}
	version = strings.Trim(version, "/")
	base := joinPath(r.Prefix, version, path)
	if base == "" {
		return fmt.Errorf("api: Register needs a non-empty path")
	}
	name := strings.ReplaceAll(base, "/", "-")
	r.patterns = append(r.patterns,
		web.Path(base+"/", withVersionHeader(version, viewset.Collection()), "api:"+name+":list"),
		web.Path(base+"/<str:id>/", withVersionHeader(version, viewset.Detail()), "api:"+name+":detail"),
	)
	r.routes = append(r.routes, routeInfo{
		Path:      base,
		Model:     viewset.Serializer.ModelName(),
		Version:   version,
		Fields:    viewset.Serializer.Fields(),
		Search:    append([]string(nil), viewset.SearchFields...),
		Filters:   append([]string(nil), viewset.FilterFields...),
		Ordering:  append([]string(nil), viewset.OrderingFields...),
		Protected: viewset.Authenticator != nil,
	})
	return nil
}

// URLs builds the router. Invalid patterns panic, matching foundry.Patterns.
func (r *Router) URLs() *web.Router {
	return web.Patterns(r.patterns...)
}

// Build builds the router and reports invalid patterns.
func (r *Router) Build() (*web.Router, error) {
	return web.NewRouter(r.patterns...)
}

func joinPath(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(part, "/")
		if part != "" {
			cleaned = append(cleaned, part)
		}
	}
	return strings.Join(cleaned, "/")
}
