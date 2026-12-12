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
	out := append([]Inline(nil), inlines...)
	for i := range out {
		if out[i].bind != nil {
			out[i].bind(&out[i])
		}
		if out[i].BasePath == "" && admin.Site != nil {
			out[i].BasePath = admin.Site.Prefix()
		}
	}
	return out
}
