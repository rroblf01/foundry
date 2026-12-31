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

func TestDevMedia(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("media"), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := &conf.Settings{Debug: true, MediaRoot: root, MediaURL: "/uploads/", AllowedHosts: []string{"example.com"}}
	handler := mountDevMedia(settings, http.NotFoundHandler())
	for path, want := range map[string]int{"/uploads/docs/a.txt": 200, "/uploads/docs/": 404, "/uploads/": 404, "/uploads/missing": 404} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != want {
			t.Errorf("%s = %d, want %d", path, recorder.Code, want)
		}
	}
}
