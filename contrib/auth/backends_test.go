package auth

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/conf"
	"github.com/rroblf01/foundry/v2/internal/cli"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
)

type rejectBackend struct{}

func (rejectBackend) Authenticate(context.Context, Credentials) (*User, error) {
	return nil, nil
}
func (rejectBackend) BackendName() string { return "tests.reject" }

type tokenState struct {
	user     *User
	requests int
	loads    int
	failLoad bool
}

type tokenBackend struct{ state *tokenState }

func (b tokenBackend) BackendName() string { return "tests.token" }

func (b tokenBackend) Authenticate(_ context.Context, credentials Credentials) (*User, error) {
	if credentials.Request != nil && credentials.Request.Header.Get("X-Token") == "secret" {
		b.state.requests++
	}
	if credentials.Password != "magic" || b.state.user == nil {
		return nil, nil
	}
	return b.state.user, nil
}

func (b tokenBackend) GetUser(_ context.Context, id int64) (*User, error) {
	b.state.loads++
	if b.state.failLoad || b.state.user == nil || b.state.user.ID != id {
		return nil, nil
	}
	return b.state.user, nil
}

func TestModelBackend(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "backend", "backend@example.com", "pw123456")
	if err != nil {
		t.Fatal(err)
	}
	backend := ModelBackend{}
	authenticated, err := backend.Authenticate(ctx, Credentials{Username: "backend", Password: "pw123456"})
	if err != nil || authenticated == nil || authenticated.ID != user.ID {
		t.Fatalf("authenticate = %+v, %v", authenticated, err)
	}
	authenticated.LastLogin = nil
	if err := ormSave(ctx, authenticated); err != nil {
		t.Fatal(err)
	}
	if loaded, err := backend.GetUser(ctx, user.ID); err != nil || loaded == nil || loaded.Username != "backend" {
		t.Fatalf("GetUser = %+v, %v", loaded, err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Username: "backend", Password: "wrong"}); err != nil || found != nil {
		t.Fatalf("wrong password = %v, %v", found, err)
	}
	user.IsActive = false
	if err := ormSave(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := backend.GetUser(ctx, user.ID); err != nil || found != nil {
		t.Fatalf("inactive GetUser = %v, %v", found, err)
	}
}

func ormSave(ctx context.Context, user *User) error {
	return orm.Save(ctx, user)
}

func TestBackendChainOrderAndUnknown(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "chained", "", "pw123456")
	if err != nil {
		t.Fatal(err)
	}
	state := &tokenState{user: user}
	RegisterBackend("tests.reject", func() Backend { return rejectBackend{} })
	RegisterBackend("tests.token", func() Backend { return tokenBackend{state: state} })
	t.Cleanup(func() {
		UnregisterBackend("tests.reject")
		UnregisterBackend("tests.token")
	})
	restore := SetBackends("tests.reject", "tests.token")
	defer restore()

	found, err := Authenticate(ctx, "chained", "magic")
	if err != nil || found == nil || found.ID != user.ID {
		t.Fatalf("chain = %+v, %v", found, err)
	}
	if state.requests != 0 {
		t.Error("request counter changed without a request")
	}
	if found, err := Authenticate(ctx, "chained", "wrong"); err != nil || found != nil {
		t.Fatalf("bad credentials = %v, %v", found, err)
	}

	restoreMissing := SetBackends("tests.missing")
	defer restoreMissing()
	if _, err := Authenticate(ctx, "chained", "pw123456"); err == nil || !strings.Contains(err.Error(), "unknown authentication backend") {
		t.Fatalf("unknown backend error = %v", err)
	}
}

func TestLoginViewCustomBackendAndSession(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "external", "", "unused")
	if err != nil {
		t.Fatal(err)
	}
	state := &tokenState{user: user}
	RegisterBackend("tests.token", func() Backend { return tokenBackend{state: state} })
	t.Cleanup(func() { UnregisterBackend("tests.token") })
	restore := SetBackends("tests.token")
	defer restore()

	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) { LoginView(w, &web.Request{Request: r}) })
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		current, ok := CurrentUser(&web.Request{Request: r})
		if !ok {
			w.Write([]byte("anon"))
			return
		}
		w.Write([]byte(current.Username))
	})
	handler := manager.Middleware(Middleware(mux))

	form := url.Values{"username": {"external"}, "password": {"magic"}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("X-Token", "secret")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("login = %d: %s", recorder.Code, recorder.Body.String())
	}
	if state.requests != 1 {
		t.Fatalf("backend requests = %d", state.requests)
	}
	var cookie *http.Cookie
	for _, candidate := range recorder.Result().Cookies() {
		if candidate.Name == "sessionid" && candidate.Value != "" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	values, found, err := store.Load(ctx, cookie.Value)
	if err != nil || !found {
		t.Fatalf("session = %v, %v", found, err)
	}
	if values[SessionBackendKey] != "tests.token" {
		t.Fatalf("stored backend = %v", values[SessionBackendKey])
	}
	who := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	who.AddCookie(cookie)
	whoRecorder := httptest.NewRecorder()
	handler.ServeHTTP(whoRecorder, who)
	if whoRecorder.Body.String() != "external" {
		t.Fatalf("whoami = %q", whoRecorder.Body.String())
	}
	if state.loads != 1 {
		t.Fatalf("session loads = %d", state.loads)
	}

	state.failLoad = true
	after := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	after.AddCookie(cookie)
	afterRecorder := httptest.NewRecorder()
	handler.ServeHTTP(afterRecorder, after)
	if afterRecorder.Body.String() != "anon" {
		t.Fatalf("failed backend load = %q", afterRecorder.Body.String())
	}
}

type plainBackend struct{ user *User }

func (b plainBackend) Authenticate(context.Context, Credentials) (*User, error) { return b.user, nil }

func TestBackendSessionNameUsesRegistry(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "plain", "", "pw123456")
	if err != nil {
		t.Fatal(err)
	}
	RegisterBackend("tests.plain", func() Backend { return plainBackend{user: user} })
	t.Cleanup(func() { UnregisterBackend("tests.plain") })
	restore := SetBackends("tests.plain")
	defer restore()
	found, backend, err := AuthenticateCredentials(ctx, Credentials{Username: "plain", Password: "anything"})
	if err != nil || found == nil || backend != "tests.plain" {
		t.Fatalf("authenticate = %+v, %q, %v", found, backend, err)
	}
	loaded, err := LoadUser(ctx, backend, user.ID)
	if err != nil || loaded == nil || loaded.Username != "plain" {
		t.Fatalf("LoadUser = %+v, %v", loaded, err)
	}
}

func TestChangePasswordCommand(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "cli-user", "", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	command, ok := cli.Lookup("changepassword")
	if !ok {
		t.Fatal("changepassword is not registered")
	}
	var out bytes.Buffer
	env := &cli.Env{Settings: &conf.Settings{}, In: strings.NewReader(""), Out: &out, Err: &out}
	if err := command.Run(ctx, env, []string{"cli-user", "--password=NewPass456!"}); err != nil {
		t.Fatalf("changepassword: %v", err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if !user.CheckPassword("NewPass456!") {
		t.Fatal("password was not changed")
	}
	if err := command.Run(ctx, env, []string{"cli-user", "--password=short"}); err == nil {
		t.Fatal("weak password accepted")
	}
	if err := command.Run(ctx, env, []string{"missing", "--password=NewPass456!"}); err == nil {
		t.Fatal("missing user accepted")
	}
}
