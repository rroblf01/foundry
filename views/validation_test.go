package views

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func TestFormViewShowsValidationFromOnValid(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "f.html"), []byte(`{{ form }}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := Engine
	Engine = templates.New(directory)
	defer func() { Engine = previous }()
	view := FormView(FormViewOptions{
		Template: "f.html",
		Form:     func() *forms.Form { return forms.New(forms.Char("name")) },
		OnValid: func(context.Context, *forms.Form) error {
			validation := &errs.ValidationError{}
			validation.Add("name", "%s", "Taken.")
			validation.Add("other", "%s", "Elsewhere.")
			return validation
		},
	})
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{"name": {"a"}}.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	view(recorder, &web.Request{Request: request})
	body := recorder.Body.String()
	if recorder.Code != http.StatusOK || !strings.Contains(body, "Taken.") || !strings.Contains(body, "Elsewhere.") {
		t.Fatalf("%d %s", recorder.Code, body)
	}
}
