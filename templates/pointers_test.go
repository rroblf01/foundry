package templates

import (
	"strings"
	"testing"
	"time"
)

func TestPointerValues(t *testing.T) {
	n, s, b, when := 5, "hi", false, time.Date(2024, 3, 5, 14, 30, 0, 0, time.UTC)
	var none *int
	type item struct {
		N    *int
		S    *string
		B    *bool
		When *time.Time
		None *int
	}
	for source, want := range map[string]string{
		`{{ x.N }}`: "5", `{{ x.S }}`: "hi", `{{ x.When|date:"Y-m-d" }}`: "2024-03-05", `{{ x.None|default:"-" }}`: "-",
		`{% if x.B %}yes{% else %}no{% endif %}`: "no", `{% if x.N == 5 %}eq{% endif %}`: "eq", `{% if x.N > 3 %}gt{% endif %}`: "gt",
		`{% if x.None %}set{% else %}unset{% endif %}`: "unset", `{{ x.N|add:1 }}`: "6", `{{ x.S|upper }}`: "HI",
		`{% if x.S == "hi" %}eq{% endif %}`: "eq", `{{ n }}`: "5",
	} {
		tmpl, err := New().Parse("t", source)
		if err != nil {
			t.Fatal(err)
		}
		var buf strings.Builder
		if err := tmpl.Render(&buf, D{"x": item{&n, &s, &b, &when, none}, "n": &n}); err != nil || buf.String() != want {
			t.Errorf("%s = %q, %v; want %q", source, buf.String(), err, want)
		}
	}
}
