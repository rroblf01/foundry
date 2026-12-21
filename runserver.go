//go:build !production

package foundry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/fixtures"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/web"
)

func init() {
	cli.Register(cli.Command{
		Name:    "runserver",
		Usage:   "runserver [addr:port]",
		Summary: "Start the development HTTP server.",
		Run:     runServer,
	})
	cli.Register(cli.Command{
		Name:    "testserver",
		Usage:   "testserver [addr:port] [--fixture=FILE ...]",
		Summary: "Load fixtures and start a development server for manual testing.",
		Run:     runTestServer,
	})
}

// runTestServer loads JSON fixtures and then serves like runserver. It is
// intended for manual integration testing, not for automated test suites.
func runTestServer(ctx context.Context, env *cli.Env, args []string) error {
	address := "127.0.0.1:8000"
	var fixturePaths []string
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "--fixture="):
			fixturePaths = append(fixturePaths, strings.TrimPrefix(arg, "--fixture="))
		case arg == "--fixture":
			return errors.New("testserver: --fixture needs a value")
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("testserver: unknown argument %q", arg)
		default:
			address = arg
		}
	}
	for _, path := range fixturePaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("testserver: fixture %s: %w", path, err)
		}
		if err := fixtures.Load(ctx, data); err != nil {
			return fmt.Errorf("testserver: fixture %s: %w", path, err)
		}
	}
	return runServer(ctx, env, []string{address})
}

func runServer(ctx context.Context, env *cli.Env, args []string) error {
	settings := env.Settings
	if settings.RootHandler == nil {
		return errors.New("runserver: Settings.RootHandler is not set")
	}
	address := "127.0.0.1:8000"
	if len(args) > 0 {
		address = args[0]
	}
	handler := buildHandler(settings)
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	fmt.Fprintf(env.Out, "Starting development server at http://%s/\n", address)
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// buildHandler mounts static files and wraps the root handler with middleware.
func buildHandler(settings *conf.Settings) http.Handler {
	handler := settings.RootHandler
	if settings.Debug && settings.StaticRoot != "" {
		prefix := settings.StaticURL
		if prefix == "" {
			prefix = "/static/"
		}
		mux := http.NewServeMux()
		mux.Handle(prefix, &web.StaticServer{Prefix: prefix, Root: settings.StaticRoot})
		mux.Handle("/", handler)
		handler = mux
	}
	handler = allowedHostsHandler(settings, handler)
	for i := len(settings.Middleware) - 1; i >= 0; i-- {
		handler = settings.Middleware[i].Process(handler)
	}
	return handler
}
