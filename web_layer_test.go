package foundry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/i18n"
)

func TestViewHeaderDecorators(t *testing.T) {
	view := func(w http.ResponseWriter, r *foundry.Request) {}
	router := foundry.Patterns(
		foundry.Path("frame/", foundry.XFrameOptionsSameOrigin(view)),
		foundry.Path("csrf/", foundry.EnsureCSRFCookie(view)),
	)
	recorder := httptest.NewRecorder()
	recorder.Header().Set("X-Frame-Options", "DENY")
	router.ServeHTTP(recorder, httptest.NewRequest("GET", "/frame/", nil))
	if got := recorder.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("frame options = %q", got)
	}
}

func TestMediaSettingsAndFormTranslation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("media"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := foundry.Configure(foundry.Settings{
		SecretKey: strings.Repeat("s", 40), MediaRoot: root, MediaURL: "/uploads",
		Databases: map[string]foundry.Database{"default": {Engine: foundry.EngineSQLite, Path: ":memory:"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resetFoundrySettings()
	if got := filesURL("a.txt"); got != "/uploads/a.txt" {
		t.Errorf("url = %q", got)
	}

	previous := forms.Translate
	defer func() { forms.Translate = previous }()
	forms.Translate = func(_ context.Context, msgid string) string { return "es:" + msgid }
	form := forms.New(forms.ChoiceField("size", forms.Label(i18n.Noop("Size")), forms.Help("Pick"), forms.Options(forms.Choice{Value: "s", Label: "Small"})))
	html := form.AsDiv()
	for _, want := range []string{">es:Size<", "es:Pick", "es:Small"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in %s", want, html)
		}
	}
	if !form.Customize("size", forms.Label("Talla")) || !strings.Contains(form.AsDiv(), "es:Talla") {
		t.Error("customize")
	}
}

func filesURL(name string) string { return files.DefaultStorage.URL(name) }

func resetFoundrySettings() {
	conf.Reset()
	files.DefaultStorage = files.NewFileSystemStorage("media", "/media/")
}
