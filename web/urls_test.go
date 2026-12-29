package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
)

func TestNamespacesKwargsAndCustomConverters(t *testing.T) {
	if err := RegisterConverter("year", `(19|20)[0-9]{2}`); err != nil {
		t.Fatal(err)
	}
	var seen map[string]string
	handler := func(w http.ResponseWriter, r *Request) {
		seen = r.Params
		_, _ = io.WriteString(w, "ok")
	}
	router := Patterns(Include("blog/", Path("<year:y>/<int:pk>/", handler, "post")).Namespace("blog"))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/blog/2024/7/", nil))
	if seen["y"] != "2024" || seen["pk"] != "7" {
		t.Fatalf("params = %v", seen)
	}
	got, err := router.Reverse("blog:post", Kwargs{"pk": 7, "y": 2024})
	if err != nil || got != "/blog/2024/7/" {
		t.Fatalf("Reverse = %q, %v", got, err)
	}
	for _, kwargs := range []Kwargs{{"y": 1, "pk": 7}, {"pk": 7}, {"y": 2024, "pk": 7, "x": 1}} {
		if _, err := router.Reverse("blog:post", kwargs); err == nil {
			t.Errorf("Reverse(%v) should fail", kwargs)
		}
	}
	engine := templates.New()
	router.SetURLResolver(engine)
	var out strings.Builder
	source := `{% url "blog:post" y=2024 pk=n %} {% url "blog:post" 2024 n as u %}{{ u }}`
	if err := engine.RenderString(&out, "u.html", source, templates.D{"n": 3}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/blog/2024/3/ /blog/2024/3/" {
		t.Fatalf("out = %q", out.String())
	}
}
