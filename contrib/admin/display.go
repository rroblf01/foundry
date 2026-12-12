package admin

import "context"

// LabelForField returns the verbose label for a field.
func (admin *ModelAdmin) LabelForField(name string) string {
	if field, ok := admin.Field(name); ok && field.VerboseName != "" {
		return field.VerboseName
	}
	return name
}

// DisplayForField renders a value using the configured display function or
// the default formatter.
func (admin *ModelAdmin) DisplayForField(name string, value any) string {
	if custom := admin.Options.DisplayFuncs[name]; custom != nil {
		return custom(context.Background(), value)
	}
	return admin.displayValue(value)
}

// DisplayForValue renders a value with the model's empty-value display.
func (admin *ModelAdmin) DisplayForValue(value any) string {
	return admin.displayValue(value)
}
