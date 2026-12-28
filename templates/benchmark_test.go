package templates

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

type benchCard struct {
	ID       int64
	Title    string
	Price    int64
	Summary  string
	Category *benchCategory
}

type benchCategory struct {
	Name string
}

func benchmarkListTemplate(b *testing.B) *Template {
	b.Helper()
	engine := New()
	source := `{% for card in cards %}<article><h2>{{ card.Title|upper }}</h2><span>{{ card.Category.Name }}</span><strong>{{ card.Price }}</strong><p>{{ card.Summary|truncatechars:40 }}</p>{% if card.ID > 10 %}<em>hot</em>{% else %}<em>new</em>{% endif %}</article>{% endfor %}`
	tmpl, err := engine.Parse("cards.html", source)
	if err != nil {
		b.Fatal(err)
	}
	return tmpl
}

func BenchmarkTemplateCatalogList24(b *testing.B) {
	tmpl := benchmarkListTemplate(b)
	cards := make([]benchCard, 24)
	for i := range cards {
		cards[i] = benchCard{
			ID:       int64(i + 1),
			Title:    fmt.Sprintf("Artículo de prueba número %02d", i),
			Price:    int64(1000 + i*25),
			Summary:  "Descripción de prueba para medir el renderizado de plantillas con listas, filtros y escape HTML.",
			Category: &benchCategory{Name: "Electrónica"},
		}
	}
	data := D{"cards": cards}
	b.ReportAllocs()
	b.ResetTimer()
	var out strings.Builder
	for i := 0; i < b.N; i++ {
		out.Reset()
		if err := tmpl.Render(&out, data); err != nil {
			b.Fatal(err)
		}
		if out.Len() == 0 {
			b.Fatal("empty output")
		}
	}
}

func TestTemplateRenderStats(t *testing.T) {
	engine := New()
	tmpl, err := engine.Parse("stats.html", `{% for item in items %}{{ item }}{% endfor %}`)
	if err != nil {
		t.Fatal(err)
	}
	engine.EnableTemplateStats(true)
	for i := 0; i < 3; i++ {
		if err := tmpl.Render(io.Discard, D{"items": []int{1, 2, 3}}); err != nil {
			t.Fatal(err)
		}
	}
	stats := engine.Stats()["stats.html"]
	if stats.Renders != 3 || stats.TotalDuration <= 0 || stats.LastDuration <= 0 || stats.TotalAllocs == 0 {
		t.Fatalf("stats = %+v", stats)
	}
	engine.ResetTemplateStats()
	if len(engine.Stats()) != 0 {
		t.Fatalf("stats after reset = %+v", engine.Stats())
	}
	engine.EnableTemplateStats(false)
	if err := tmpl.Render(io.Discard, D{"items": []int{4}}); err != nil {
		t.Fatal(err)
	}
	if len(engine.Stats()) != 0 {
		t.Fatalf("disabled stats recorded: %+v", engine.Stats())
	}
}
