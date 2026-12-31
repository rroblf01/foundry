package templates

import (
	stdcontext "context"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/templatehook"
)

// Model relations (foundry.FK and foundry.M2M) need a context to load, so
// templates reach them through these methods: {{ post.Author.Name }} and
// {% for tag in post.Tags.All %} work as in Django. Objects loaded with
// SelectRelated and PrefetchRelated cost no queries.
type (
	toOneRelation interface {
		TemplateRelated(stdcontext.Context) (any, error)
	}
	toManyRelation interface {
		TemplateAll(stdcontext.Context) (any, error)
	}
)

func renderContext(state *renderState) stdcontext.Context {
	if state != nil && state.request != nil {
		return state.request.Context()
	}
	return stdcontext.Background()
}

// relationPointer returns a pointer to a relation held by value, whose methods
// have pointer receivers.
func relationPointer(value any) any {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Struct || rv.Type().PkgPath() == "" {
		return nil
	}
	pointer := reflect.PointerTo(rv.Type())
	if !pointer.Implements(reflect.TypeFor[toOneRelation]()) && !pointer.Implements(reflect.TypeFor[toManyRelation]()) {
		return nil
	}
	copied := reflect.New(rv.Type())
	copied.Elem().Set(rv)
	return copied.Interface()
}

// relationSegment resolves one segment of a path on a relation. It reports
// whether value was a relation that handles the segment.
func relationSegment(state *renderState, value any, segment string) (any, bool, error) {
	switch relation := relationPointer(value).(type) {
	case toManyRelation:
		all := strings.EqualFold(segment, "all")
		if !all && !strings.EqualFold(segment, "count") {
			return nil, false, nil
		}
		items, err := relation.TemplateAll(renderContext(state))
		if err != nil || all {
			return items, true, err
		}
		return reflect.ValueOf(items).Len(), true, nil
	case toOneRelation:
		// The key is known without loading the object.
		if strings.EqualFold(segment, "id") || strings.EqualFold(segment, "isset") {
			return nil, false, nil
		}
		target, err := relation.TemplateRelated(renderContext(state))
		if err != nil {
			return nil, true, err
		}
		// Fields of the related object win over those of the relation, so
		// that a model may have a field called Value or Key.
		if target != nil {
			rv := reflect.ValueOf(target)
			if rv.Kind() == reflect.Pointer && rv.Elem().Kind() == reflect.Struct &&
				(accessPlanFor(rv.Type(), segment).found() || accessPlanFor(rv.Elem().Type(), segment).found()) {
				return access(target, segment), true, nil
			}
		}
		// FK.Get takes a context, which templates cannot pass.
		if strings.EqualFold(segment, "get") {
			return target, true, nil
		}
		if found := access(value, segment); found != nil {
			return found, true, nil
		}
		return access(target, segment), true, nil
	}
	return nil, false, nil
}

// relationResult replaces a to-one relation by the object it points to, so
// that {{ post.Author }} writes the author.
func relationResult(state *renderState, value any) (any, error) {
	if relation, ok := relationPointer(value).(toOneRelation); ok {
		return relation.TemplateRelated(renderContext(state))
	}
	return value, nil
}

// reverseSegment resolves a segment that is no field or method of a model as a
// reverse relation: {% for book in author.book_set.all %}.
func reverseSegment(state *renderState, value any, segment string) (any, bool, error) {
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv = rv.Elem()
	}
	if templatehook.Reverse == nil || rv.Kind() != reflect.Struct || rv.Type().PkgPath() == "" ||
		accessPlanFor(rv.Type(), segment).found() || accessPlanFor(reflect.PointerTo(rv.Type()), segment).found() {
		return nil, false, nil
	}
	return templatehook.Reverse(renderContext(state), value, segment)
}
