package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func changePasswordRequest(t *testing.T, handler http.Handler, cookie *http.Cookie, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	method := http.MethodGet
	var body *strings.Reader
	if values != nil {
		method = http.MethodPost
		body = strings.NewReader(values.Encode())
	}
	var request *http.Request
	if body == nil {
		request = httptest.NewRequest(method, "/password_change/", nil)
	} else {
		request = httptest.NewRequest(method, "/password_change/", body)
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestPasswordChangeView(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "changer", "changer@example.com", "OldPass123!")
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
		}
		w.Write([]byte("logged"))
	})
	mux.HandleFunc("/password_change/", func(w http.ResponseWriter, r *http.Request) {
		PasswordChangeView(w, &web.Request{Request: r})
	})
	mux.HandleFunc("/password_change/done/", func(w http.ResponseWriter, r *http.Request) {
		PasswordChangeDoneView(w, &web.Request{Request: r})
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

	anonymous := changePasswordRequest(t, handler, nil, nil)
	if anonymous.Code != http.StatusFound || !strings.HasPrefix(anonymous.Header().Get("Location"), LoginURL+"?next=") {
		t.Fatalf("anonymous = %d %q", anonymous.Code, anonymous.Header().Get("Location"))
	}

	currentCookie := loginAs(t, handler, "/login")
	otherCookie := loginAs(t, handler, "/login")
	if got := whoami(t, handler, currentCookie); got != "changer" {
		t.Fatalf("before = %q", got)
	}

	form := changePasswordRequest(t, handler, currentCookie, nil)
	if form.Code != http.StatusOK || !strings.Contains(form.Body.String(), `name="old_password"`) {
		t.Fatalf("form = %d %q", form.Code, form.Body.String())
	}

	wrong := changePasswordRequest(t, handler, currentCookie, url.Values{
		"old_password": {"WrongPass123!"}, "new_password1": {"NewPass456!"}, "new_password2": {"NewPass456!"},
	})
	if wrong.Code != http.StatusOK || !strings.Contains(wrong.Body.String(), "old password was entered incorrectly") {
		t.Fatalf("wrong old = %d %q", wrong.Code, wrong.Body.String())
	}
	if got := whoami(t, handler, currentCookie); got != "changer" {
		t.Fatalf("session after wrong password = %q", got)
	}

	mismatch := changePasswordRequest(t, handler, currentCookie, url.Values{
		"old_password": {"OldPass123!"}, "new_password1": {"NewPass456!"}, "new_password2": {"Different456!"},
	})
	if mismatch.Code != http.StatusOK || !strings.Contains(mismatch.Body.String(), "didn’t match") {
		t.Fatalf("mismatch = %d %q", mismatch.Code, mismatch.Body.String())
	}

	weak := changePasswordRequest(t, handler, currentCookie, url.Values{
		"old_password": {"OldPass123!"}, "new_password1": {"short"}, "new_password2": {"short"},
	})
	if weak.Code != http.StatusOK || !strings.Contains(weak.Body.String(), "too short") {
		t.Fatalf("weak = %d %q", weak.Code, weak.Body.String())
	}

	changed := changePasswordRequest(t, handler, currentCookie, url.Values{
		"old_password": {"OldPass123!"}, "new_password1": {"NewPass456!"}, "new_password2": {"NewPass456!"},
	})
	if changed.Code != http.StatusFound || changed.Header().Get("Location") != PasswordChangeDoneURL {
		t.Fatalf("change = %d %q", changed.Code, changed.Header().Get("Location"))
	}

	if got := whoami(t, handler, currentCookie); got != "changer" {
		t.Fatalf("current session was invalidated = %q", got)
	}
	if got := whoami(t, handler, otherCookie); got != "anon" {
		t.Fatalf("other session survived = %q", got)
	}
	if authenticated, err := Authenticate(ctx, "changer", "OldPass123!"); err != nil || authenticated != nil {
		t.Errorf("old password still works: %v, %v", authenticated, err)
	}
	if authenticated, err := Authenticate(ctx, "changer", "NewPass456!"); err != nil || authenticated == nil {
		t.Errorf("new password does not work: %v, %v", authenticated, err)
	}

	done := httptest.NewRequest(http.MethodGet, "/password_change/done/", nil)
	done.AddCookie(currentCookie)
	doneRecorder := httptest.NewRecorder()
	handler.ServeHTTP(doneRecorder, done)
	if doneRecorder.Code != http.StatusOK || !strings.Contains(doneRecorder.Body.String(), "has been changed") {
		t.Fatalf("done = %d %q", doneRecorder.Code, doneRecorder.Body.String())
	}

	put := httptest.NewRequest(http.MethodPut, "/password_change/", nil)
	put.AddCookie(currentCookie)
	putRecorder := httptest.NewRecorder()
	handler.ServeHTTP(putRecorder, put)
	if putRecorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT = %d", putRecorder.Code)
	}
}

func TestPasswordChangeUpdatesSessionHash(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "hash", "", "OldPass123!")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	handler := manager.Middleware(Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webRequest := &web.Request{Request: r}
		switch r.URL.Path {
		case "/login":
			if err := Login(w, webRequest, user); err != nil {
				t.Error(err)
			}
		case "/password_change/":
			PasswordChangeView(w, webRequest)
		case "/whoami":
			current, ok := CurrentUser(webRequest)
			if !ok {
				w.Write([]byte("anon"))
				return
			}
			w.Write([]byte(current.Username))
		}
	})))

	cookie := loginAs(t, handler, "/login")
	recorder := changePasswordRequest(t, handler, cookie, url.Values{
		"old_password": {"OldPass123!"}, "new_password1": {"NewPass456!"}, "new_password2": {"NewPass456!"},
	})
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := whoami(t, handler, cookie); got != "hash" {
		t.Fatalf("whoami = %q", got)
	}
	values, found, err := store.Load(ctx, cookie.Value)
	if err != nil || !found {
		t.Fatalf("session = %v, %v", found, err)
	}
	updated, err := orm.Objects[User]().Filter("ID", user.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := values[SessionHashKey].(string)
	if hash == "" || hash == SessionAuthHash(user) || hash != SessionAuthHash(updated) {
		t.Fatalf("session hash was not rotated: %q", hash)
	}
}

func TestPasswordChangeURLs(t *testing.T) {
	router := URLs()
	for name, want := range map[string]string{
		"password_change":      "password_change/",
		"password_change_done": "password_change/done/",
	} {
		got, err := router.Reverse(name)
		if err != nil {
			t.Errorf("Reverse(%s): %v", name, err)
			continue
		}
		if !strings.HasSuffix(got, want) {
			t.Errorf("Reverse(%s) = %q, want suffix %q", name, got, want)
		}
	}
}
