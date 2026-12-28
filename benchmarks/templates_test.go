package benchmarks

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
)

type benchItem struct {
	Name  string
	Price int
}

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

func templateListBenchmark(b testing.TB) (*templates.Engine, templates.D) {
	b.Helper()
	engine := templates.New()
	if _, err := engine.Parse("card.html", `<li class="card"><h3>{{ card.Title|upper }}</h3><span>{{ card.Category.Name }}</span><strong>{{ card.Price }}</strong><p>{{ card.Summary|truncatechars:40 }}</p>{% if card.ID > 10 %}<em>hot</em>{% else %}<em>new</em>{% endif %}</li>`); err != nil {
		b.Fatal(err)
	}
	source := `<main class="catalog">{% for card in cards %}{% include "card.html" with card=card only %}{% endfor %}</main>`
	if _, err := engine.Parse("list.html", source); err != nil {
		b.Fatal(err)
	}
	cards := make([]benchCard, 24)
	for i := range cards {
		cards[i] = benchCard{
			ID:       int64(i + 1),
			Title:    fmt.Sprintf("Producto de prueba número %02d", i+1),
			Price:    int64(1000 + i*25),
			Summary:  "Descripción de prueba para medir el renderizado de plantillas con listas, filtros y escape HTML.",
			Category: &benchCategory{Name: "Electrónica"},
		}
	}
	return engine, templates.D{"cards": cards}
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

func BenchmarkTemplateList24Include(b *testing.B) {
	engine, data := templateListBenchmark(b)
	var out strings.Builder
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out.Reset()
		if err := engine.Render(&out, "list.html", data); err != nil {
			b.Fatal(err)
		}
		if out.Len() == 0 {
			b.Fatal("empty output")
		}
	}
}

func BenchmarkTemplateDetailPage(b *testing.B) {
	engine := templates.New()
	include := `<h1>{{ listing.Title|title }}</h1><div class="price">{{ listing.Price }}</div><p>{{ listing.Description|truncatewords:30 }}</p>{% if listing.Category %}<a href="/c/{{ listing.Category.Slug }}">{{ listing.Category.Name }}</a>{% endif %}{% for tag in listing.Tags %}<span>{{ tag|lower }}</span>{% endfor %}`
	if _, err := engine.Parse("detail.html", include); err != nil {
		b.Fatal(err)
	}
	data := templates.D{"listing": struct {
		Title       string
		Price       string
		Description string
		Category    *struct {
			Name string
			Slug string
		}
		Tags []string
	}{
		Title:       "artículo destacado",
		Price:       "$1.250.000",
		Description: "Descripción detallada del producto con varias palabras para medir el renderizado de una página de detalle.",
		Category: &struct {
			Name string
			Slug string
		}{Name: "Electrónica", Slug: "electronica"},
		Tags: []string{"Nuevo", "Oferta", "Destacado"},
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := engine.Render(io.Discard, "detail.html", data); err != nil {
			b.Fatal(err)
		}
	}
}
