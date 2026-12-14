package forms

import (
	"net/url"
	"testing"
)

func BenchmarkFormBinding(b *testing.B) {
	form := New(Char("name", Required()), Integer("age"), Boolean("active"),
		ChoiceField("kind", Options(
			Choice{Value: "a", Label: "A"}, Choice{Value: "b", Label: "B"},
		)))
	values := url.Values{"name": {"Alice"}, "age": {"42"}, "active": {"on"}, "kind": {"a"}}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		form.Bind(values)
		if !form.IsValid() {
			b.Fatalf("errors = %v", form.Errors())
		}
		_ = form.CleanedData()
		_ = form.AsDiv()
	}
}
