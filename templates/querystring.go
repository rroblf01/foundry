package templates

import (
	"fmt"
	"io"
	"net/url"
	"reflect"
)

type resetCycleNode struct{ cycle *cycleNode }

type queryStringNode struct {
	values []keyValue
	line   int
}

// renderQueryString implements Django's {% querystring %}: the current query
// string with the given parameters replaced. A None value removes one and a
// list repeats it. It needs "request" in the context.
func renderQueryString(typed queryStringNode, state *renderState, ctx *context, w io.Writer) error {
	query := url.Values{}
	if request, ok := ctx.get("request"); ok {
		// Both *http.Request and Foundry's request expose a URL field.
		value := reflect.Indirect(reflect.ValueOf(request))
		if value.Kind() == reflect.Struct {
			if field := value.FieldByName("URL"); field.IsValid() {
				if current, ok := field.Interface().(*url.URL); ok && current != nil {
					query = current.Query()
				}
			}
		}
	}
	for _, pair := range typed.values {
		value, err := eval(pair.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		query.Del(pair.key)
		switch {
		case value == nil:
		case isSequence(value):
			for _, item := range listValues(value) {
				query.Add(pair.key, fmt.Sprint(item))
			}
		default:
			query.Set(pair.key, fmt.Sprint(value))
		}
	}
	out := ""
	if len(query) > 0 {
		out = "?" + query.Encode()
	}
	return writeValue(w, out, state.autoescape)
}
