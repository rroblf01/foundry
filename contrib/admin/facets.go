package admin

import (
	"context"
	"errors"
	"fmt"
	"maps"
)

// ShowFacets says when the changelist filters show the number of objects
// behind each choice, like ModelAdmin.show_facets.
type ShowFacets int

const (
	// FacetsAllow shows counts when the user asks for them ("?_facets=True").
	FacetsAllow ShowFacets = iota
	// FacetsAlways always shows counts.
	FacetsAlways
	// FacetsNever never shows counts.
	FacetsNever
)

const facetsParam = "_facets"

// facetChoices returns specs whose choice labels carry the number of objects
// each choice would list, keeping the search, date hierarchy and other filters.
func (admin *ModelAdmin) facetChoices(ctx context.Context, specs []filterSpec, query listQuery) ([]filterSpec, error) {
	out := make([]filterSpec, len(specs))
	for i, spec := range specs {
		out[i] = spec
		choices := make([]FilterChoice, len(spec.choices))
		for j, choice := range spec.choices {
			choices[j] = choice
			if choice.Value == "" {
				continue
			}
			faceted := query
			faceted.Filters = maps.Clone(query.Filters)
			faceted.Filters[spec.filter.Name] = choice.Value
			count, err := admin.countRows(ctx, faceted)
			if errors.Is(err, errInvalidFilter) {
				continue
			}
			if err != nil {
				return nil, err
			}
			choices[j].Label = fmt.Sprintf("%s (%d)", choice.Label, count)
		}
		out[i].choices = choices
	}
	return out, nil
}
