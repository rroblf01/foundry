package admin

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// maxDeletionLines bounds the objects listed on a confirmation page; the
// summary counts are always complete.
const maxDeletionLines = 100

type deletionEntry struct {
	model string
	label string
	url   string
}

// deletionPlan is what deleting a set of objects would touch, the counterpart
// of the list Django's delete confirmation page shows.
type deletionPlan struct {
	counts    map[string]int
	related   []deletionEntry
	omitted   int
	protected []deletionEntry
}

// planDeletion walks the reverse foreign keys of the objects about to be
// deleted: CASCADE rows are listed (and followed), PROTECT and RESTRICT rows
// block the deletion.
func (admin *ModelAdmin) planDeletion(ctx context.Context, ids []int64) (*deletionPlan, error) {
	plan := &deletionPlan{counts: map[string]int{}}
	seen := map[string]map[int64]bool{admin.Schema.Table: {}}
	for _, id := range ids {
		seen[admin.Schema.Table][id] = true
	}
	plan.counts[capFirst(admin.VerboseNamePlural)] = len(seen[admin.Schema.Table])

	type pending struct {
		table string
		ids   []int64
	}
	queue := []pending{{admin.Schema.Table, ids}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, ops := range orm.Operations() {
			schema := ops.Schema
			if len(schema.PrimaryKey) > 1 {
				continue
			}
			for _, field := range schema.Fields {
				if field.TargetTable != current.table || field.Inherited {
					continue
				}
				protect := field.OnDelete == "PROTECT" || field.OnDelete == "RESTRICT"
				if !protect && field.OnDelete != "CASCADE" {
					continue
				}
				items, err := ops.NewQuery().Filter(field.Name+"__in", current.ids).All(ctx)
				if err != nil {
					return nil, err
				}
				pk := primaryKeyName(schema)
				target, registered := admin.adminForTable(schema.Table)
				model, plural := verboseNames(schema, "", "")
				if registered {
					model, plural = target.VerboseName, target.VerboseNamePlural
				}
				var next []int64
				for _, item := range items {
					id := relatedPK(item, pk)
					entry := deletionEntry{model: capFirst(model), label: relatedLabel(ops, item)}
					if registered {
						entry.url = fmt.Sprintf("%s%s/%s/%d/change/", target.Site.Prefix(),
							target.AppLabel, strings.ToLower(target.Name), id)
					}
					if protect {
						plan.protected = append(plan.protected, entry)
						continue
					}
					if seen[schema.Table] == nil {
						seen[schema.Table] = map[int64]bool{}
					}
					if seen[schema.Table][id] {
						continue
					}
					seen[schema.Table][id] = true
					next = append(next, id)
					plan.counts[capFirst(plural)]++
					if len(plan.related) < maxDeletionLines {
						plan.related = append(plan.related, entry)
					} else {
						plan.omitted++
					}
				}
				if len(next) > 0 {
					queue = append(queue, pending{schema.Table, next})
				}
			}
		}
	}
	return plan, nil
}

func (admin *ModelAdmin) adminForTable(table string) (*ModelAdmin, bool) {
	if admin.Site == nil {
		return nil, false
	}
	for _, registered := range admin.Site.Registered() {
		if registered.Schema.Table == table {
			return registered, true
		}
	}
	return nil, false
}

func writeDeletionEntries(builder *strings.Builder, entries []deletionEntry) {
	builder.WriteString(`<ul class="deleted-objects">`)
	for i, entry := range entries {
		if i == maxDeletionLines {
			break
		}
		label := html.EscapeString(entry.label)
		if entry.url != "" {
			label = fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(entry.url), label)
		}
		fmt.Fprintf(builder, `<li>%s: %s</li>`, html.EscapeString(entry.model), label)
	}
	builder.WriteString(`</ul>`)
}

// writeSummary lists the per-model counts and the cascaded objects. It writes
// nothing when only the selected objects themselves would be deleted.
func (plan *deletionPlan) writeSummary(builder *strings.Builder) {
	if len(plan.related) == 0 {
		return
	}
	names := make([]string, 0, len(plan.counts))
	for name := range plan.counts {
		names = append(names, name)
	}
	sort.Strings(names)
	builder.WriteString(`<h2>Summary</h2><ul>`)
	for _, name := range names {
		fmt.Fprintf(builder, `<li>%s: %d</li>`, html.EscapeString(name), plan.counts[name])
	}
	builder.WriteString(`</ul><h2>Related objects that will also be deleted</h2>`)
	writeDeletionEntries(builder, plan.related)
	if plan.omitted > 0 {
		fmt.Fprintf(builder, `<p class="muted">… and %d more.</p>`, plan.omitted)
	}
}

// renderProtected explains why the objects cannot be deleted.
func renderProtected(w http.ResponseWriter, r *web.Request, user *auth.User, admin *ModelAdmin, plan *deletionPlan, title string) {
	var builder strings.Builder
	builder.WriteString(`<div class="module delete-confirmation"><p>Cannot delete because these protected related objects would be left without their reference. Delete or reassign them first:</p>`)
	writeDeletionEntries(&builder, plan.protected)
	fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s">%s</a></p></div>`,
		html.EscapeString(listPath(admin)), html.EscapeString(siteText(r.Context(), "Back")))
	page(w, r, user, title, builder.String())
}
