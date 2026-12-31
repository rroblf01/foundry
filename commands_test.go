//go:build !production

package foundry_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
)

func TestRegisterCommand(t *testing.T) {
	foundry.RegisterCommand(foundry.Command{
		Name:    "greet-test",
		Usage:   "greet-test name",
		Summary: "Say hello.",
		Run: func(_ context.Context, env *foundry.CommandEnv, args []string) error {
			fmt.Fprintf(env.Out, "hello %s", strings.Join(args, " "))
			return nil
		},
	})
	var out, errOut bytes.Buffer
	settings := foundry.Settings{SecretKey: "test-secret-key", Debug: true, Databases: map[string]foundry.Database{
		"default": {Engine: foundry.EngineSQLite, Path: ":memory:"},
	}}
	code := foundry.Main(context.Background(), settings, []string{"greet-test", "Ada"}, foundry.IO{Out: &out, Err: &errOut})
	if code != 0 || out.String() != "hello Ada" {
		t.Fatalf("code = %d, out = %q, err = %q", code, out.String(), errOut.String())
	}
}

func TestNewHandlerRunsMiddleware(t *testing.T) {
	handler, err := foundry.NewHandler(foundry.Settings{
		SecretKey: "test-secret-key",
		Debug:     true,
		Databases: map[string]foundry.Database{"default": {Engine: foundry.EngineSQLite, Path: ":memory:"}},
		Middleware: []foundry.Middleware{foundry.MiddlewareFunc(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Test", "yes")
				next.ServeHTTP(w, r)
			})
		})},
		RootHandler: http.NotFoundHandler(),
	})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "http://localhost/", nil))
	if recorder.Code != http.StatusNotFound || recorder.Header().Get("X-Test") != "yes" {
		t.Fatalf("code = %d, header = %q", recorder.Code, recorder.Header().Get("X-Test"))
	}
}
