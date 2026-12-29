package foundry

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/internal/runtimeutil"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/web"
)

// ProductionOptions configures the production HTTP server.
type ProductionOptions struct {
	Addr              string
	CertFile          string
	KeyFile           string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration

	// MaxBodyBytes limits request bodies. Zero selects 10 MiB.
	MaxBodyBytes int64

	// StaticMaxAge sets Cache-Control max-age for static files. Zero disables
	// the header.
	StaticMaxAge time.Duration

	// RateLimit is the maximum requests per RateWindow per client IP. Zero
	// disables global rate limiting.
	RateLimit int
	// RateWindow is the fixed rate-limit window. Zero selects one minute.
	RateWindow time.Duration
	// RateLimitTrustProxy uses the first X-Forwarded-For address as the
	// client key when running behind a trusted reverse proxy.
	RateLimitTrustProxy bool

	// Listener overrides Addr. It is used by tests and embedding.
	Listener net.Listener

	// Drain optionally coordinates graceful shutdown with streaming handlers
	// and readiness checks. Nil uses Settings.Drain or creates an internal
	// drain during serve.
	Drain conf.DrainController
}

func (o ProductionOptions) withDefaults() ProductionOptions {
	if o.Addr == "" {
		o.Addr = ":8000"
	}
	if o.ReadHeaderTimeout <= 0 {
		o.ReadHeaderTimeout = 5 * time.Second
	}
	if o.ReadTimeout <= 0 {
		o.ReadTimeout = 30 * time.Second
	}
	// WriteTimeout stays zero by default so SSE and other streaming
	// responses are not cut off.
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 120 * time.Second
	}
	if o.ShutdownTimeout <= 0 {
		o.ShutdownTimeout = 10 * time.Second
	}
	if o.MaxBodyBytes <= 0 {
		o.MaxBodyBytes = 10 << 20
	}
	return o
}

func init() {
	cli.Register(cli.Command{
		Name:    "serve",
		Usage:   "serve [--addr addr:port] [--tls-cert file --tls-key file]",
		Summary: "Start the production HTTP or HTTPS server.",
		Run:     runServe,
	})
}

func runServe(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	addr := flags.String("addr", ":8000", "listen address")
	cert := flags.String("tls-cert", "", "TLS certificate file")
	key := flags.String("tls-key", "", "TLS private key file")
	readHeader := flags.Duration("read-header-timeout", 5*time.Second, "header read timeout")
	readTimeout := flags.Duration("read-timeout", 30*time.Second, "request read timeout")
	writeTimeout := flags.Duration("write-timeout", 0, "response write timeout (0 allows streaming)")
	idleTimeout := flags.Duration("idle-timeout", 120*time.Second, "keep-alive idle timeout")
	shutdownTimeout := flags.Duration("shutdown-timeout", 10*time.Second, "graceful shutdown timeout")
	maxBody := flags.Int64("max-body-bytes", 10<<20, "maximum request body size")
	staticMaxAge := flags.Duration("static-max-age", time.Hour, "Cache-Control max-age for static files")
	rateLimit := flags.Int("rate-limit", 0, "maximum requests per rate window per client IP (0 disables)")
	rateWindow := flags.Duration("rate-window", time.Minute, "fixed rate-limit window")
	rateTrustProxy := flags.Bool("rate-limit-trust-proxy", false, "use X-Forwarded-For for the rate-limit key")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if env.Settings.RootHandler == nil {
		return errors.New("serve: Settings.RootHandler is not set")
	}
	runtimeutil.ApplyCgroupMemoryLimit()
	return serveProduction(ctx, env.Settings, ProductionOptions{
		Addr:                *addr,
		CertFile:            *cert,
		KeyFile:             *key,
		ReadHeaderTimeout:   *readHeader,
		ReadTimeout:         *readTimeout,
		WriteTimeout:        *writeTimeout,
		IdleTimeout:         *idleTimeout,
		ShutdownTimeout:     *shutdownTimeout,
		MaxBodyBytes:        *maxBody,
		StaticMaxAge:        *staticMaxAge,
		RateLimit:           *rateLimit,
		RateWindow:          *rateWindow,
		RateLimitTrustProxy: *rateTrustProxy,
	}, env.Out)
}

func serveProduction(ctx context.Context, settings *conf.Settings, options ProductionOptions, out io.Writer) error {
	options = options.withDefaults()
	if (options.CertFile == "") != (options.KeyFile == "") {
		return errors.New("serve: --tls-cert and --tls-key must be used together")
	}
	listener := options.Listener
	if listener == nil {
		opened, err := net.Listen("tcp", options.Addr)
		if err != nil {
			return err
		}
		listener = opened
	}
	drain := options.Drain
	if drain == nil && settings != nil {
		drain = settings.Drain
	}
	if drain == nil {
		drain = web.NewDrain()
	}
	options.Drain = drain
	server := newProductionServer(settings, options)
	if out != nil {
		scheme := "http"
		if options.CertFile != "" {
			scheme = "https"
		}
		fmt.Fprintf(out, "Serving at %s://%s/\n", scheme, listener.Addr())
	}
	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		if options.CertFile != "" {
			errCh <- server.ServeTLS(listener, options.CertFile, options.KeyFile)
			return
		}
		errCh <- server.Serve(listener)
	}()
	select {
	case <-signalCtx.Done():
		drain.Start()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), options.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			select {
			case <-errCh:
			case <-time.After(time.Second):
			}
			return err
		}
		err := <-errCh
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func newProductionServer(settings *conf.Settings, options ProductionOptions) *http.Server {
	handler := productionHandler(settings, options)
	if options.RateLimit > 0 {
		limiter := middleware.RateLimit{
			Limit:      options.RateLimit,
			Window:     options.RateWindow,
			TrustProxy: options.RateLimitTrustProxy,
		}
		handler = limiter.Process(handler)
	}
	if options.MaxBodyBytes > 0 {
		handler = limitRequestBody(handler, options.MaxBodyBytes)
	}
	if options.Drain != nil {
		handler = options.Drain.Middleware(handler)
	}
	return &http.Server{
		Addr:              options.Addr,
		Handler:           handler,
		ReadHeaderTimeout: options.ReadHeaderTimeout,
		ReadTimeout:       options.ReadTimeout,
		WriteTimeout:      options.WriteTimeout,
		IdleTimeout:       options.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
}

func limitRequestBody(next http.Handler, max int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, max)
		}
		next.ServeHTTP(w, r)
	})
}

// productionHandler always mounts static files when StaticRoot is configured,
// unlike the debug-only static mounting used by runserver. Static requests
// bypass application middleware (sessions, CSRF, auth) and keep only host
// validation and security headers.
func productionHandler(settings *conf.Settings, options ProductionOptions) http.Handler {
	handler := settings.RootHandler
	if handler == nil {
		handler = http.NotFoundHandler()
	}
	handler = allowedHostsHandler(settings, handler)
	for i := len(settings.Middleware) - 1; i >= 0; i-- {
		handler = settings.Middleware[i].Process(handler)
	}
	handler = web.WithRequestState(handler)
	return mountStatic(settings, handler, options.StaticMaxAge)
}

func mountStatic(settings *conf.Settings, app http.Handler, maxAge time.Duration) http.Handler {
	if settings.StaticRoot == "" {
		return app
	}
	prefix := settings.StaticURL
	if prefix == "" {
		prefix = "/static/"
	}
	static := &web.StaticServer{Prefix: prefix, Root: settings.StaticRoot, MaxAge: maxAge}
	staticHandler := allowedHostsHandler(settings, static)
	staticHandler = middleware.SecurityFromSettings().Process(staticHandler)
	mux := http.NewServeMux()
	mux.Handle(prefix, staticHandler)
	mux.Handle("/", app)
	return mux
}
