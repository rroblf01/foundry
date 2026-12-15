package admin

import "context"

func (admin *ModelAdmin) formFor(ctx context.Context, object any) (Form, error) {
	if admin.newFormFor != nil {
		return admin.newFormFor(ctx, object)
	}
	return admin.newForm()
}

func (admin *ModelAdmin) fieldsetsFor(ctx context.Context, object any) []Fieldset {
	if admin.Options.GetFieldsets != nil {
		return admin.Options.GetFieldsets(ctx, object)
	}
	return admin.Options.Fieldsets
}

func (admin *ModelAdmin) inlineInstances(ctx context.Context, object any) []Inline {
	var inlines []Inline
	switch {
	case admin.Options.GetInlineInstances != nil:
		inlines = admin.Options.GetInlineInstances(ctx, object)
	case admin.Options.GetFormsets != nil:
		inlines = admin.Options.GetFormsets(ctx, object)
	default:
		inlines = admin.Options.Inlines
	}
	out := make([]Inline, len(inlines))
	basePath := ""
	if admin.Site != nil {
		basePath = admin.Site.Prefix()
	}
	for i := range inlines {
		out[i] = cloneInline(inlines[i])
		bindInlineTree(&out[i], basePath)
	}
	return out
}
