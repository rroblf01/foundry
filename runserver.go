//go:build !production

package foundry

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/contrib/staticfiles"
	"github.com/rroblf01/foundry/v3/fixtures"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/internal/autoreload"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/internal/scaffold"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/web"
)

func init() {
	cli.Register(cli.Command{
		Name:    "runserver",
		Usage:   "runserver [addr:port] [--noreload]",
		Summary: "Start the development HTTP server.",
		Run:     runReloading,
	})
	cli.Register(cli.Command{
		Name:    "startapp",
		Usage:   "startapp name [--crud]",
		Summary: "Create an application in this project.",
		Run:     runStartApp,
	})
	cli.Register(cli.Command{
		Name:    "testserver",
		Usage:   "testserver [addr:port] [--fixture=FILE ...]",
		Summary: "Load fixtures and start a development server for manual testing.",
		Run:     runTestServer,
	})
}

// runStartApp is "foundry startapp" run from the project directory, like
// manage.py startapp.
func runStartApp(_ context.Context, env *cli.Env, args []string) error {
	options := scaffold.AppOptions{ProjectDir: "."}
	for _, arg := range args {
		switch {
		case arg == "--crud":
			options.CRUD = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("startapp: unknown argument %q", arg)
		case options.Name == "":
			options.Name = arg
		default:
			return errors.New("usage: startapp name [--crud]")
		}
	}
	if options.Name == "" {
		return errors.New("usage: startapp name [--crud]")
	}
	module, err := scaffold.ModulePath(options.ProjectDir)
	if err != nil {
		return err
	}
	options.Module = module
	if err := scaffold.StartApp(options); err != nil {
		return err
	}
	fmt.Fprintf(env.Out, "Application %s created.\n", options.Name)
	if !options.CRUD {
		fmt.Fprintf(env.Out, "Add %q to Settings.InstalledApps, import it and include its URLs.\n", module+"/"+options.Name)
	}
	return nil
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

// runReloading is the runserver command: with Debug on, and the sources of the
// project in the working directory, it rebuilds and restarts the server when
// they change.
func runReloading(ctx context.Context, env *cli.Env, args []string) error {
	reload := true
	var rest []string
	for _, arg := range args {
		switch {
		case arg == "--noreload":
			reload = false
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("runserver: unknown argument %q", arg)
		default:
			rest = append(rest, arg)
		}
	}
	if !reload || !env.Settings.Debug || env.Settings.RootHandler == nil || !autoreload.Available(".") {
		return runServer(ctx, env, rest)
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return autoreload.Run(ctx, autoreload.Options{
		Dir:  ".",
		Args: append(append([]string{"runserver"}, rest...), "--noreload"),
		Skip: []string{env.Settings.MediaRoot, env.Settings.StaticRoot},
		Out:  env.Out,
		Err:  env.Err,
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

// NewHandler, a development and testing helper that builds with the "production"
// tag leave out, configures the settings and returns the handler runserver serves:
// RootHandler wrapped in the middleware stack, with ALLOWED_HOSTS checked and,
// when Debug is on, static and media files. Give it to testclient.New to test
// a project end to end, or mount it in your own http.Server.
func NewHandler(s Settings) (http.Handler, error) {
	if err := conf.Configure(s); err != nil {
		return nil, err
	}
	configureMedia(conf.Get())
	if err := i18n.LoadConfiguredCatalogs(); err != nil {
		return nil, err
	}
	if conf.Get().RootHandler == nil {
		return nil, errors.New("foundry: Settings.RootHandler is not set")
	}
	return buildHandler(conf.Get()), nil
}

// buildHandler mounts static files and wraps the root handler with middleware.
func buildHandler(settings *conf.Settings) http.Handler {
	handler := settings.RootHandler
	handler = allowedHostsHandler(settings, handler)
	for i := len(settings.Middleware) - 1; i >= 0; i-- {
		handler = settings.Middleware[i].Process(handler)
	}
	handler = web.WithRequestState(handler)
	if settings.Debug {
		return mountDevMedia(settings, mountDevStatic(settings, handler))
	}
	return handler
}

// mountDevStatic is Django's DEBUG static handling: files are served straight
// from StaticFilesDirs and each application's static directory, without
// running collectstatic. Other paths under StaticURL fall back to StaticRoot.
func mountDevStatic(settings *conf.Settings, app http.Handler) http.Handler {
	prefix := settings.StaticURL
	if prefix == "" {
		prefix = "/static/"
	}
	// An absolute StaticURL points at another server.
	if !strings.HasPrefix(prefix, "/") || !strings.HasSuffix(prefix, "/") || prefix == "/" {
		return mountStatic(settings, app, 0)
	}
	fallback := mountStatic(settings, app, 0)
	found := allowedHostsHandler(settings, middleware.SecurityFromSettings().Process(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			source, ok := staticfiles.Find(settings, strings.TrimPrefix(r.URL.Path, prefix))
			if !ok {
				fallback.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFile(w, r, source)
		})))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, prefix) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			found.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

// mountDevMedia serves uploaded files from MediaRoot, like Django's static()
// helper for MEDIA_URL in development. Directories are not listed.
func mountDevMedia(settings *conf.Settings, app http.Handler) http.Handler {
	prefix := settings.MediaURL
	if settings.MediaRoot == "" || !strings.HasPrefix(prefix, "/") || prefix == "/" {
		return app
	}
	root := os.DirFS(settings.MediaRoot)
	media := allowedHostsHandler(settings, middleware.SecurityFromSettings().Process(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name := strings.TrimPrefix(r.URL.Path, prefix)
			if info, err := fs.Stat(root, name); err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			http.ServeFileFS(w, r, root, name)
		})))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, prefix) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			media.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}
