package foundry

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/web"
)

func TestProductionHandlerServesStaticFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "app.css"), []byte("body{color:red}"), 0644); err != nil {
		t.Fatal(err)
	}
	settings := &conf.Settings{
		AllowedHosts: []string{"example.com"},
		StaticRoot:   root,
		StaticURL:    "/static/",
		RootHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = csrf.Token(r)
			w.Write([]byte("root"))
		}),
	}
	handler := productionHandler(settings, ProductionOptions{StaticMaxAge: time.Hour})

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "body{color:red}" {
		t.Fatalf("static = %d %q", recorder.Code, recorder.Body.String())
	}
	if cacheControl := recorder.Header().Get("Cache-Control"); cacheControl != "public, max-age=3600" {
		t.Errorf("cache control = %q", cacheControl)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "text/css") {
		t.Errorf("content type = %q", contentType)
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "root" {
		t.Fatalf("root = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestProductionServerConfiguration(t *testing.T) {
	server := newProductionServer(&conf.Settings{RootHandler: http.NotFoundHandler()}, ProductionOptions{
		Addr:              "127.0.0.1:9999",
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       3 * time.Second,
		WriteTimeout:      4 * time.Second,
		IdleTimeout:       5 * time.Second,
	})
	if server.Addr != "127.0.0.1:9999" || server.ReadHeaderTimeout != 2*time.Second ||
		server.ReadTimeout != 3*time.Second || server.WriteTimeout != 4*time.Second ||
		server.IdleTimeout != 5*time.Second {
		t.Fatalf("server config = %+v", server)
	}
	if server.TLSConfig == nil || server.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLS config = %+v", server.TLSConfig)
	}
	if server.MaxHeaderBytes != 1<<20 {
		t.Fatalf("max header bytes = %d", server.MaxHeaderBytes)
	}
}

func TestServeRequiresCertificatePair(t *testing.T) {
	err := serveProduction(context.Background(), &conf.Settings{RootHandler: http.NotFoundHandler()}, ProductionOptions{
		CertFile: "cert.pem",
	}, io.Discard)
	if err == nil {
		t.Fatal("serve accepted a certificate without a key")
	}
}

func TestProductionServerTLSAndShutdown(t *testing.T) {
	certFile, keyFile := writeTestCertificate(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveProduction(ctx, &conf.Settings{
			AllowedHosts: []string{"127.0.0.1"},
			RootHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("secure"))
			}),
		}, ProductionOptions{
			Listener: listener, CertFile: certFile, KeyFile: keyFile,
			ShutdownTimeout: 2 * time.Second,
		}, io.Discard)
	}()
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
		}},
	}
	url := "https://" + listener.Addr().String() + "/"
	var body string
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(url)
		if err == nil {
			data, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil {
				t.Fatal(readErr)
			}
			body = string(data)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("TLS server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if body != "secure" {
		t.Fatalf("body = %q", body)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func writeTestCertificate(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile := filepath.Join(dir, "cert.pem")
	keyFile := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestProductionServerPlainHTTP(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveProduction(ctx, &conf.Settings{
			AllowedHosts: []string{"127.0.0.1"},
			RootHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("plain"))
			}),
		}, ProductionOptions{Listener: listener, ShutdownTimeout: 2 * time.Second}, io.Discard)
	}()
	client := &http.Client{Timeout: 2 * time.Second}
	url := "http://" + listener.Addr().String() + "/"
	deadline := time.Now().Add(5 * time.Second)
	for {
		response, err := client.Get(url)
		if err == nil {
			data, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(data) != "plain" {
				t.Fatalf("body = %q", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestProductionBodyLimit(t *testing.T) {
	options := ProductionOptions{MaxBodyBytes: 8}.withDefaults()
	handler := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	}), options.MaxBodyBytes)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("way too many bytes")))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", recorder.Code)
	}
	if options.MaxBodyBytes != 8 {
		t.Fatalf("explicit limit overwritten: %d", options.MaxBodyBytes)
	}
}

func TestProductionServerRateLimit(t *testing.T) {
	settings := &conf.Settings{
		AllowedHosts: []string{"example.com"},
		RootHandler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	}
	server := newProductionServer(settings, ProductionOptions{
		RateLimit:  1,
		RateWindow: time.Minute,
	})
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		recorder := httptest.NewRecorder()
		server.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
		if recorder.Code != want {
			t.Fatalf("request %d = %d, want %d", i+1, recorder.Code, want)
		}
	}
}

func TestProductionStaticBypassesApplicationMiddleware(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "app.css"), []byte("body{}"), 0644); err != nil {
		t.Fatal(err)
	}
	settings := &conf.Settings{
		AllowedHosts: []string{"example.com"},
		StaticRoot:   root,
		StaticURL:    "/static/",
		Middleware:   []conf.Middleware{middleware.CSRF{}},
		RootHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = csrf.Token(r)
			w.Write([]byte("root"))
		}),
	}
	handler := productionHandler(settings, ProductionOptions{StaticMaxAge: time.Hour})

	static := httptest.NewRecorder()
	handler.ServeHTTP(static, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if static.Code != http.StatusOK || static.Body.String() != "body{}" {
		t.Fatalf("static = %d %q", static.Code, static.Body.String())
	}
	if static.Header().Get("Set-Cookie") != "" {
		t.Fatalf("static response set cookies through middleware: %q", static.Header().Get("Set-Cookie"))
	}
	if static.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("static missing security header: %v", static.Header())
	}

	app := httptest.NewRecorder()
	handler.ServeHTTP(app, httptest.NewRequest(http.MethodGet, "/", nil))
	if app.Code != http.StatusOK || app.Header().Get("Set-Cookie") == "" {
		t.Fatalf("application response = %d cookies=%q", app.Code, app.Header().Get("Set-Cookie"))
	}
}

func TestProductionDrainClosesStreamsAndFinishesInflight(t *testing.T) {
	drain := NewDrain()
	var hookRan atomic.Bool
	drain.OnStart(func() { hookRan.Store(true) })
	streamStarted := make(chan struct{})
	slowStarted := make(chan struct{})
	settings := &conf.Settings{
		AllowedHosts: []string{"127.0.0.1"},
		RootHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/ping":
				w.Write([]byte("pong"))
			case "/stream":
				w.Header().Set("Content-Type", "text/event-stream")
				flusher := w.(http.Flusher)
				flusher.Flush()
				close(streamStarted)
				<-web.DrainDone(r.Context())
				w.Write([]byte("drained"))
			case "/slow":
				close(slowStarted)
				time.Sleep(80 * time.Millisecond)
				w.Write([]byte("slow-done"))
			}
		}),
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveProduction(ctx, settings, ProductionOptions{
			Listener: listener, Drain: drain, ShutdownTimeout: 2 * time.Second,
		}, io.Discard)
	}()
	baseURL := "http://" + listener.Addr().String()
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err := client.Get(baseURL + "/ping")
		if err == nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	streamRespCh := make(chan *http.Response, 1)
	streamErrCh := make(chan error, 1)
	go func() {
		response, err := client.Get(baseURL + "/stream")
		if err != nil {
			streamErrCh <- err
			return
		}
		streamRespCh <- response
	}()
	select {
	case <-streamStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not start")
	}
	slowDone := make(chan string, 1)
	slowErr := make(chan error, 1)
	go func() {
		response, err := client.Get(baseURL + "/slow")
		if err != nil {
			slowErr <- err
			return
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			slowErr <- err
			return
		}
		slowDone <- string(data)
	}()
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow request did not start")
	}
	cancel()
	drainDeadline := time.Now().Add(time.Second)
	for (!drain.Draining() || !hookRan.Load()) && time.Now().Before(drainDeadline) {
		time.Sleep(time.Millisecond)
	}
	if !drain.Draining() || !hookRan.Load() {
		t.Fatalf("drain not started or hook did not run: draining=%v hook=%v", drain.Draining(), hookRan.Load())
	}
	var response *http.Response
	select {
	case response = <-streamRespCh:
	case err := <-streamErrCh:
		t.Fatalf("stream request: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not return headers")
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "drained" {
		t.Fatalf("stream body = %q", body)
	}
	select {
	case data := <-slowDone:
		if data != "slow-done" {
			t.Fatalf("slow body = %q", data)
		}
	case err := <-slowErr:
		t.Fatalf("slow request: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("slow in-flight request did not finish")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve shutdown = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down")
	}
}
