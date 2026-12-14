package api

import (
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/web"
)

// Router registers ViewSets and builds their URL patterns.
type Router struct {
	Prefix   string
	patterns []web.Pattern
	routes   []routeInfo
}

type routeInfo struct {
	Path      string
	Model     string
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

// Register adds collection and detail routes for a ViewSet.
func (r *Router) Register[T any](path string, viewset *ViewSet[T]) error {
	if viewset == nil || viewset.Serializer == nil {
		return fmt.Errorf("api: Register %q needs a ViewSet with a Serializer", path)
	}
	if strings.Trim(path, "/") == "" {
		return fmt.Errorf("api: Register needs a non-empty path")
	}
	base := joinPath(r.Prefix, path)
	if base == "" {
		return fmt.Errorf("api: Register needs a non-empty path")
	}
	name := strings.ReplaceAll(base, "/", "-")
	r.patterns = append(r.patterns,
		web.Path(base+"/", viewset.Collection(), "api:"+name+":list"),
		web.Path(base+"/<str:id>/", viewset.Detail(), "api:"+name+":detail"),
	)
	r.routes = append(r.routes, routeInfo{
		Path:      base,
		Model:     viewset.Serializer.ModelName(),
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
