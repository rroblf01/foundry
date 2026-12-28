package testclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func setupClient(t *testing.T) (*Client, context.Context, sessions.Store, http.Handler) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateUser(ctx, "alice", "alice@example.com", "secret"); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("home")) })
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) })
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		if user, ok := auth.CurrentUser(&web.Request{Request: r}); ok {
			w.Write([]byte(user.Username))
			return
		}
		w.Write([]byte("anon"))
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		fmt.Fprintf(w, "%s %s %s %s", r.Method, r.URL.RawQuery, r.Header.Get("X-Test"), body)
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "flavor", Value: "chocolate", Path: "/"})
		w.Write([]byte("set"))
	})
	mux.HandleFunc("/read-cookie", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("flavor")
		if err != nil {
			w.Write([]byte("none"))
			return
		}
		w.Write([]byte(cookie.Value))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("final")) })
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "n": 3})
	})
	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		fmt.Fprintf(w, "submitted:%s", r.PostFormValue("name"))
	})

	handler := manager.Middleware(auth.Middleware(csrf.Protect(mux)))
	client := New(handler)
	client.SessionStore = store
	return client, ctx, store, handler
}

func TestClientBasics(t *testing.T) {
	client, _, _, _ := setupClient(t)
	response, err := client.Get("/hello")
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Text() != "hello" {
		t.Fatalf("hello = %d %q", response.StatusCode, response.Text())
	}

	echo, err := client.Get("/echo", url.Values{"a": {"1"}, "b": {"2"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(echo.Text(), "GET") || !strings.Contains(echo.Text(), "a=1") {
		t.Fatalf("echo = %q", echo.Text())
	}

	jsonResponse, err := client.Get("/json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := jsonResponse.JSON(&decoded); err != nil || decoded["ok"] != true || decoded["n"] != float64(3) {
		t.Fatalf("json = %v, %v", decoded, err)
	}

	cookieResponse, err := client.Get("/cookie")
	if err != nil {
		t.Fatal(err)
	}
	if cookieResponse.StatusCode != http.StatusOK {
		t.Fatalf("cookie status = %d", cookieResponse.StatusCode)
	}
	read, err := client.Get("/read-cookie")
	if err != nil {
		t.Fatal(err)
	}
	if read.Text() != "chocolate" {
		t.Fatalf("cookie = %q", read.Text())
	}
	if value, ok := client.Cookie("flavor"); !ok || value != "chocolate" {
		t.Fatalf("stored cookie = %q, %v", value, ok)
	}

	if _, err := client.EnsureCSRF(); err != nil {
		t.Fatal(err)
	}
	post, err := client.Post("/echo", url.Values{"name": {"alice"}}, WithHeader("X-Test", "yes"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(post.Text(), "POST") || !strings.Contains(post.Text(), "yes") || !strings.Contains(post.Text(), "name=alice") {
		t.Fatalf("post echo = %q", post.Text())
	}
}

func TestClientRedirectsAndDo(t *testing.T) {
	client, _, _, _ := setupClient(t)
	response, err := client.Get("/redirect")
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusFound || response.Header.Get("Location") != "/final" {
		t.Fatalf("redirect = %d %q", response.StatusCode, response.Header.Get("Location"))
	}
	target, err := response.RedirectURL()
	if err != nil || target.Path != "/final" {
		t.Fatalf("redirect URL = %v, %v", target, err)
	}

	client.FollowRedirects = true
	followed, err := client.Get("/redirect")
	if err != nil {
		t.Fatal(err)
	}
	if followed.StatusCode != http.StatusOK || followed.Text() != "final" {
		t.Fatalf("followed = %d %q", followed.StatusCode, followed.Text())
	}

	request, err := http.NewRequest(http.MethodGet, "http://testserver/hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := client.Do(request)
	if err != nil || direct.Text() != "hello" {
		t.Fatalf("Do = %q, %v", direct.Text(), err)
	}
}

func TestClientCSRF(t *testing.T) {
	client, _, _, _ := setupClient(t)
	missing, err := client.Post("/submit", url.Values{"name": {"alice"}})
	if err != nil {
		t.Fatal(err)
	}
	if missing.StatusCode != http.StatusForbidden {
		t.Fatalf("unprotected POST = %d, want 403", missing.StatusCode)
	}

	protected, _, _, _ := setupClient(t)
	protected.EnforceCSRF = true
	response, err := protected.Post("/submit", url.Values{"name": {"alice"}})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Text() != "submitted:alice" {
		t.Fatalf("CSRF POST = %d %q", response.StatusCode, response.Text())
	}
	if protected.CSRFToken() == "" {
		t.Fatal("no CSRF token after the request")
	}

	token, err := protected.EnsureCSRF()
	if err != nil || token == "" {
		t.Fatalf("EnsureCSRF = %q, %v", token, err)
	}
	if _, err := protected.Post("/submit", url.Values{"name": {"bob"}}); err != nil {
		t.Fatal(err)
	}
}

func TestClientLoginAndLogout(t *testing.T) {
	client, ctx, _, _ := setupClient(t)
	if err := client.Login(ctx, "alice", "wrong"); err != ErrInvalidCredentials {
		t.Fatalf("wrong password = %v", err)
	}
	if err := client.Login(ctx, "alice", "secret"); err != nil {
		t.Fatalf("login: %v", err)
	}
	response, err := client.Get("/whoami")
	if err != nil || response.Text() != "alice" {
		t.Fatalf("whoami = %q, %v", response.Text(), err)
	}
	if err := client.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	response, err = client.Get("/whoami")
	if err != nil || response.Text() != "anon" {
		t.Fatalf("after logout = %q, %v", response.Text(), err)
	}

	noStore := New(http.NotFoundHandler())
	if err := noStore.Login(ctx, "alice", "secret"); err != ErrNoSessionStore {
		t.Fatalf("missing store error = %v", err)
	}
}

func TestClientHelpers(t *testing.T) {
	client, _, _, _ := setupClient(t)
	if _, err := client.Put("/echo", url.Values{"x": {"1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Patch("/echo", url.Values{"x": {"2"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Delete("/echo"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.PostJSON("/echo", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	client.SetCookie(&http.Cookie{Name: "manual", Value: "value", Path: "/"})
	if value, ok := client.Cookie("manual"); !ok || value != "value" {
		t.Fatalf("manual cookie = %q, %v", value, ok)
	}
	client.ClearCookies()
	if _, ok := client.Cookie("manual"); ok {
		t.Fatal("ClearCookies did not clear")
	}
}
