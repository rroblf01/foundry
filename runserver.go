package foundry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/rroblf01/foundry/conf"
	"github.com/rroblf01/foundry/internal/cli"
	"github.com/rroblf01/foundry/web"
)

func init() {
	cli.Register(cli.Command{
		Name:    "runserver",
		Usage:   "runserver [addr:port]",
		Summary: "Start the development HTTP server.",
		Run:     runServer,
	})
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
	for i := len(settings.Middleware) - 1; i >= 0; i-- {
		handler = settings.Middleware[i].Process(handler)
	}
	return handler
}
