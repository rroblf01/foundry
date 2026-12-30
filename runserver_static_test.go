//go:build !production

package foundry

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestDebugServesStaticSourcesWithoutCollectstatic(t *testing.T) {
	sources := t.TempDir()
	if err := os.WriteFile(filepath.Join(sources, "site.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("app")) })
	handler := mountDevStatic(&conf.Settings{
		Debug: true, AllowedHosts: []string{"example.com"}, StaticURL: "/static/",
		StaticFilesDirs: []string{sources},
	}, app)
	for path, want := range map[string]string{"/static/site.css": "body{}", "/page": "app", "/static/missing.css": "app"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Body.String() != want {
			t.Errorf("%s = %d %q, want %q", path, recorder.Code, recorder.Body.String(), want)
		}
	}
}
