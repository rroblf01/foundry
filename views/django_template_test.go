package views

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/messages"
	"github.com/rroblf01/foundry/v3/templates"
)

func TestDjangoStyleTemplateNames(t *testing.T) {
	page := NewPaginator(5, 2).GetPage("2")
	page.Items = []string{"c", "d"}
	source := `{% for x in page_obj %}{{ x }}{% endfor %} {{ page_obj.number }}/{{ page_obj.paginator.num_pages }}` +
		` {% if page_obj.has_previous %}{{ page_obj.previous_page_number }}{% endif %} {{ page_obj.object_list|length }}` +
		` {% for message in messages %}<p class="{{ message.tags }}">{{ message }} {{ message.message }} {{ message.level_tag }}</p>{% endfor %}`
	data := templates.D{"page_obj": page, "messages": []messages.Message{{Level: messages.Success, Text: "Saved", ExtraTags: "big"}}}
	var out strings.Builder
	if err := templates.New().RenderString(&out, "t", source, data); err != nil {
		t.Fatal(err)
	}
	want := `cd 2/3 1 2 <p class="big success">Saved Saved success</p>`
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

func TestPaginatorRanges(t *testing.T) {
	paginator := NewPaginator(100, 5)
	if got := fmt.Sprint(paginator.ElidedPageRange(10, 2, 1)); got != "[1 0 8 9 10 11 12 0 20]" {
		t.Errorf("elided = %s", got)
	}
	if got := fmt.Sprint(paginator.ElidedPageRange(4, 1, 1)); got != "[1 2 3 4 5 0 20]" {
		t.Errorf("elided near start = %s", got)
	}
	if paginator.GetPage("x").Number != 1 || paginator.GetPage("999").Number != 20 || paginator.GetPage("0").Number != 20 {
		t.Error("GetPage did not clamp")
	}
	if NewPaginator(0, 5).GetPage("3").Number != 1 {
		t.Error("empty GetPage")
	}
}
