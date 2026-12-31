package admin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/web"
)

// initialData prefills an add form from Options.GetInitial and then from the
// query string ("?Name=x&Tags=1,2"), like get_changeform_initial_data.
func (admin *ModelAdmin) initialData(ctx context.Context, r *web.Request, form Form) map[string]any {
	initial := map[string]any{}
	if admin.Options.GetInitial != nil {
		for name, value := range admin.Options.GetInitial(ctx) {
			initial[name] = value
		}
	}
	query := r.URL.Query()
	for _, field := range form.Fields() {
		if field.Type == forms.TypePassword || !query.Has(field.Name) {
			continue
		}
		value := query.Get(field.Name)
		if field.Type == forms.TypeModelMultiple {
			initial[field.Name] = strings.Split(value, ",")
			continue
		}
		initial[field.Name] = value
	}
	return initial
}
