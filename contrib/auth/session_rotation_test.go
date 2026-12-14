package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
)

func loginAs(t *testing.T, handler http.Handler, path string) *http.Cookie {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("login %s status = %d", path, recorder.Code)
	}
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatalf("login %s did not set a session cookie", path)
	return nil
}

func whoami(t *testing.T, handler http.Handler, cookie *http.Cookie) string {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder.Body.String()
}

func TestPasswordChangeInvalidatesSession(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "rotate", "rotate@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if err := Login(w, &web.Request{Request: r}, user); err != nil {
			t.Error(err)
			return
		}
		w.Write([]byte("logged"))
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		current, ok := CurrentUser(&web.Request{Request: r})
		if !ok {
			w.Write([]byte("anon"))
			return
		}
		w.Write([]byte(current.Username))
	})
	handler := manager.Middleware(Middleware(mux))

	cookie := loginAs(t, handler, "/login")
	if got := whoami(t, handler, cookie); got != "rotate" {
		t.Fatalf("before change = %q", got)
	}

	if err := user.SetPassword("NewPass456!"); err != nil {
		t.Fatal(err)
	}
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if got := whoami(t, handler, cookie); got != "anon" {
		t.Fatalf("session survived password change = %q", got)
	}

	if _, ok, err := store.Load(ctx, cookie.Value); err != nil || !ok {
		t.Fatalf("server-side session should remain until logout/reset: %v, %v", ok, err)
	}
}

func TestPasswordResetInvalidatesStoredSessions(t *testing.T) {
	connection, ctx := setup(t)
	alice, err := CreateUser(ctx, "alice", "alice@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "bob", "bob@example.com", "BobPass123!")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	previousStore := SessionStore
	SessionStore = store
	t.Cleanup(func() { SessionStore = previousStore })

	manager := sessions.NewManager(store)
	mux := http.NewServeMux()
	mux.HandleFunc("/login/alice", func(w http.ResponseWriter, r *http.Request) {
		if err := Login(w, &web.Request{Request: r}, alice); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/login/bob", func(w http.ResponseWriter, r *http.Request) {
		if err := Login(w, &web.Request{Request: r}, bob); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		current, ok := CurrentUser(&web.Request{Request: r})
		if !ok {
			w.Write([]byte("anon"))
			return
		}
		w.Write([]byte(current.Username))
	})
	handler := manager.Middleware(Middleware(mux))

	aliceCookie := loginAs(t, handler, "/login/alice")
	bobCookie := loginAs(t, handler, "/login/bob")
	if got := whoami(t, handler, aliceCookie); got != "alice" {
		t.Fatalf("alice before reset = %q", got)
	}
	if got := whoami(t, handler, bobCookie); got != "bob" {
		t.Fatalf("bob before reset = %q", got)
	}

	token, err := GeneratePasswordResetToken(alice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResetPasswordByID(ctx, alice.ID, token, "NewPass456!"); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := store.Load(ctx, aliceCookie.Value); err != nil || ok {
		t.Errorf("alice session survived reset: %v, %v", ok, err)
	}
	if _, ok, err := store.Load(ctx, bobCookie.Value); err != nil || !ok {
		t.Errorf("bob session was removed: %v, %v", ok, err)
	}
	if got := whoami(t, handler, aliceCookie); got != "anon" {
		t.Errorf("alice cookie still authenticated = %q", got)
	}
	if got := whoami(t, handler, bobCookie); got != "bob" {
		t.Errorf("bob session broke = %q", got)
	}

	// A fresh login with the new password works and installs a new hash.
	updated, err := Authenticate(ctx, "alice", "NewPass456!")
	if err != nil || updated == nil {
		t.Fatalf("authenticate = %v, %v", updated, err)
	}
}

func TestCookieSessionInvalidatedByPasswordChange(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "cookie", "cookie@example.com", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewCookieManager("test-cookie-secret")
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if err := Login(w, &web.Request{Request: r}, user); err != nil {
			t.Error(err)
		}
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		current, ok := CurrentUser(&web.Request{Request: r})
		if !ok {
			w.Write([]byte("anon"))
			return
		}
		w.Write([]byte(current.Username))
	})
	handler := manager.Middleware(Middleware(mux))

	cookie := loginAs(t, handler, "/login")
	if got := whoami(t, handler, cookie); got != "cookie" {
		t.Fatalf("before change = %q", got)
	}
	if err := user.SetPassword("NewPass456!"); err != nil {
		t.Fatal(err)
	}
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if got := whoami(t, handler, cookie); got != "anon" {
		t.Fatalf("signed cookie survived password change = %q", got)
	}
	if _, ok := CurrentUser(&web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}); ok {
		t.Error("CurrentUser leaked")
	}
}
