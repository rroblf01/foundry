package admin

import "context"

func resolveHook(ctx context.Context, hook func(context.Context) []string, fallback []string) []string {
	if hook == nil {
		return fallback
	}
	if values := hook(ctx); values != nil {
		return values
	}
	return fallback
}

// ListDisplayFor returns the changelist columns for ctx.
func (admin *ModelAdmin) ListDisplayFor(ctx context.Context) []string {
	return resolveHook(ctx, admin.Options.GetListDisplay, admin.Options.ListDisplay)
}

// ListFilterFor returns the changelist filters for ctx.
func (admin *ModelAdmin) ListFilterFor(ctx context.Context) []string {
	return resolveHook(ctx, admin.Options.GetListFilter, admin.Options.ListFilter)
}

// CustomFiltersFor returns custom changelist filters for ctx. A nil result
// from GetCustomFilters falls back to Options.CustomFilters.
func (admin *ModelAdmin) CustomFiltersFor(ctx context.Context) []Filter {
	if admin.Options.GetCustomFilters != nil {
		if filters := admin.Options.GetCustomFilters(ctx); filters != nil {
			return filters
		}
	}
	return admin.Options.CustomFilters
}

// SearchFieldsFor returns the search lookups for ctx.
func (admin *ModelAdmin) SearchFieldsFor(ctx context.Context) []string {
	return resolveHook(ctx, admin.Options.GetSearchFields, admin.Options.SearchFields)
}

// OrderingFor returns the default ordering for ctx.
func (admin *ModelAdmin) OrderingFor(ctx context.Context) []string {
	return resolveHook(ctx, admin.Options.GetOrdering, admin.Options.Ordering)
}

// ReadonlyFieldsFor returns the read-only form fields for ctx.
func (admin *ModelAdmin) ReadonlyFieldsFor(ctx context.Context) []string {
	return resolveHook(ctx, admin.Options.GetReadonlyFields, admin.Options.ReadOnlyFields)
}

func filterFieldNames(fields []string, remove []string) []string {
	if len(remove) == 0 {
		return fields
	}
	excluded := make(map[string]bool, len(remove))
	for _, name := range remove {
		excluded[name] = true
	}
	out := make([]string, 0, len(fields))
	for _, name := range fields {
		if !excluded[name] {
			out = append(out, name)
		}
	}
	return out
}
