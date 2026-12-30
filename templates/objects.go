package templates

import "reflect"

// HTMLer is a value that renders itself as markup, such as a form. {{ value }}
// writes TemplateHTML without escaping it.
type HTMLer interface {
	TemplateHTML() string
}

// safeAttributes marks the methods and fields of a value whose string result
// is already markup.
type safeAttributes interface {
	TemplateSafe(name string) bool
}

// attributeProvider resolves names that are neither fields nor methods, such as
// {{ form.email }}.
type attributeProvider interface {
	TemplateAttr(name string) (any, bool)
}

// markSafe keeps the string result of a markup attribute unescaped.
func markSafe(owner any, name string, result any) any {
	if text, ok := result.(string); ok {
		if provider, ok := owner.(safeAttributes); ok && provider.TemplateSafe(name) {
			return safeString(text)
		}
	}
	return result
}

// attribute asks the value itself for a name reflection did not find.
func attribute(owner reflect.Value, name string) any {
	if !owner.CanInterface() {
		return nil
	}
	if provider, ok := owner.Interface().(attributeProvider); ok {
		if value, found := provider.TemplateAttr(name); found {
			return value
		}
	}
	return nil
}
