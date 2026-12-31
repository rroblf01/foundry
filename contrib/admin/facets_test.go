package admin

import (
	"net/http"
	"strings"
	"testing"
)

func TestSearchHelpTextAndFacets(t *testing.T) {
	options := Options{
		ListDisplay: []string{"Name", "Status"}, ListFilter: []string{"Status"},
		SearchFields: []string{"Name"}, SearchHelpText: "Searches <names>.",
	}
	handler, cookie, _ := newCustomFilterHarness(t, options, TypedHooks[customFilterItem]{})
	base := "/filters/admin/customfilteritem/"
	get := func(target string) string {
		response := do(handler, http.MethodGet, target, cookie, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("%s = %d", target, response.Code)
		}
		return response.Body.String()
	}

	plain := get(base)
	for _, want := range []string{`aria-describedby="search-help"`, `id="search-help">Searches &lt;names&gt;.</p>`, ">Show counts</a>", ">Published</option>"} {
		if !strings.Contains(plain, want) {
			t.Errorf("changelist misses %q", want)
		}
	}
	// Counts keep the search and ignore the filter's own selection.
	faceted := get(base + "?_facets=True&status=draft")
	for _, want := range []string{">Draft (1)</option>", ">Published (2)</option>", ">Hide counts</a>", `name="_facets" value="True"`} {
		if !strings.Contains(faceted, want) {
			t.Errorf("faceted changelist misses %q", want)
		}
	}
	if searched := get(base + "?_facets=True&q=Beta"); !strings.Contains(searched, ">Draft (0)</option>") || !strings.Contains(searched, ">Published (1)</option>") {
		t.Error("counts must honour the search term")
	}
}

func TestFacetsAlwaysAndNever(t *testing.T) {
	for mode, counted := range map[ShowFacets]bool{FacetsAlways: true, FacetsNever: false} {
		handler, cookie, _ := newCustomFilterHarness(t, Options{ListFilter: []string{"Status"}, ShowFacets: mode}, TypedHooks[customFilterItem]{})
		body := do(handler, http.MethodGet, "/filters/admin/customfilteritem/?_facets=True", cookie, nil).Body.String()
		if strings.Contains(body, ">Published (2)</option>") != counted || strings.Contains(body, "counts</a>") {
			t.Errorf("mode %d: unexpected facets", mode)
		}
	}
}
