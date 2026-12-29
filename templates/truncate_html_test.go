package templates

import (
	"strings"
	"testing"
)

func TestTruncateHTML(t *testing.T) {
	for _, tc := range []struct {
		text  string
		limit int
		words bool
		want  string
	}{
		{"<p>Joel is a slug</p>", 7, false, "<p>Joel i…</p>"},
		{"<p>Joel is a slug</p>", 2, true, "<p>Joel is…</p>"},
		{"<p><b>one <br> two</b> three</p>", 2, true, "<p><b>one <br> two…</b></p>"},
		{"<i>a &amp; b</i>", 4, false, "<i>a &amp;…</i>"},
		{"<i>short</i>", 20, false, "<i>short</i>"},
		{"<p>x</p>", 0, false, ""},
	} {
		if got := truncateHTML(tc.text, tc.limit, tc.words); got != tc.want {
			t.Errorf("truncateHTML(%q, %d, %v) = %q, want %q", tc.text, tc.limit, tc.words, got, tc.want)
		}
	}
}

func TestTruncateHTMLFiltersEscapeUntrustedInput(t *testing.T) {
	const payload = "<img src=x onerror=alert(1) "
	for _, filter := range []string{"truncatechars_html:50", "truncatewords_html:50"} {
		var out strings.Builder
		if err := New().RenderString(&out, "t.html", "{{ u|"+filter+" }}", D{"u": payload}); err != nil {
			t.Fatal(err)
		}
		if value := out.String(); value != "&lt;img src=x onerror=alert(1) " {
			t.Errorf("%s = %q", filter, value)
		}
	}
}
