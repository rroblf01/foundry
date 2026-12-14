package benchmarks

import (
	"io"
	"testing"

	"github.com/rroblf01/foundry/v2/templates"
)

type benchItem struct {
	Name  string
	Price int
}

func BenchmarkTemplateRender(b *testing.B) {
	engine := templates.New()
	if _, err := engine.Parse("bench.html",
		`{% for item in items %}{{ item.Name }}: {{ item.Price }}{% endfor %}`); err != nil {
		b.Fatal(err)
	}
	items := make([]benchItem, 10)
	for i := range items {
		items[i] = benchItem{Name: "item", Price: i}
	}
	data := templates.D{"items": items}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := engine.Render(io.Discard, "bench.html", data); err != nil {
			b.Fatal(err)
		}
	}
}
