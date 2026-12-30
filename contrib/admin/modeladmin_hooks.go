package admin

import (
	"context"
	"net/url"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// RequestUser returns the staff user of the admin request behind ctx, the
// counterpart of request.user inside ModelAdmin methods.
func RequestUser(ctx context.Context) *auth.User {
	user, _ := ctx.Value(editorKey{}).(*auth.User)
	return user
}

// fillComputed loads the listed objects once and renders the TypedHooks
// columns into the changelist rows.
func fillComputed[T any](ctx context.Context, hooks TypedHooks[T], pkName string, columns []string, rows []map[string]any) error {
	var wanted []string
	for _, name := range columns {
		if hooks.Columns[name] != nil {
			wanted = append(wanted, name)
		}
	}
	if len(wanted) == 0 || len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = toInt64(row["__id"])
	}
	queryset := orm.Objects[T]()
	if hooks.GetQueryset != nil {
		queryset = hooks.GetQueryset(ctx, queryset)
	}
	objects, err := queryset.Filter(pkName+"__in", ids).All(ctx)
	if err != nil {
		return err
	}
	byID := make(map[int64]*T, len(objects))
	for i := range objects {
		byID[relatedPK(&objects[i], pkName)] = &objects[i]
	}
	for i, row := range rows {
		if object := byID[ids[i]]; object != nil {
			for _, name := range wanted {
				row[name] = hooks.Columns[name](ctx, object)
			}
		}
	}
	return nil
}

// changelistFilters is the query parameter that carries the changelist state
// through the add, change and delete pages, as Django's preserved filters do.
const changelistFilters = "_changelist_filters"

// filtersSuffix is the query string added to links leaving a changelist.
func filtersSuffix(r *web.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + url.Values{changelistFilters: {r.URL.RawQuery}}.Encode()
}

// preservedSuffix carries the parameter on to the next admin page.
func preservedSuffix(r *web.Request) string {
	raw := r.URL.Query().Get(changelistFilters)
	if raw == "" {
		return ""
	}
	return "?" + url.Values{changelistFilters: {raw}}.Encode()
}

// preservedListPath is the changelist the user came from. Only the query is
// taken from the request, so it cannot redirect elsewhere.
func preservedListPath(r *web.Request, admin *ModelAdmin) string {
	values, err := url.ParseQuery(r.URL.Query().Get(changelistFilters))
	if err != nil || len(values) == 0 {
		return listPath(admin)
	}
	return listPath(admin) + "?" + values.Encode()
}
