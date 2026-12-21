package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestUserManagerNormalization(t *testing.T) {
	_, ctx := setup(t)
	user, err := Users.CreateUser(ctx, "  ManagerUser  ", "  Manager@Example.COM ", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "ManagerUser" || user.Email != "manager@example.com" {
		t.Fatalf("normalized = %+v", user)
	}
	if _, err := Users.CreateUser(ctx, "ManagerUser", "other@example.com", "Pass1234!"); err == nil {
		t.Fatal("duplicate normalized username accepted")
	}
	found, err := Users.GetByEmail(ctx, "MANAGER@example.com")
	if err != nil || found.ID != user.ID {
		t.Fatalf("GetByEmail = %+v, %v", found, err)
	}
	if _, err := Users.CreateUserValidated(ctx, "weak", "", "short"); err == nil {
		t.Fatal("weak password accepted by validated manager")
	}
	superuser, err := Users.CreateSuperuser(ctx, "  Super  ", "", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if superuser.Username != "Super" || !superuser.IsStaff || !superuser.IsSuperuser {
		t.Fatalf("superuser = %+v", superuser)
	}
}

func TestAuthSignals(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "signal-user", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	var loggedIn, loggedOut, failed int
	disconnectIn := UserLoggedIn.Connect(func(sender any, kwargs map[string]any) error {
		loggedIn++
		if sender.(*User).ID != user.ID {
			t.Errorf("login sender = %v", sender)
		}
		return nil
	})
	defer disconnectIn()
	disconnectOut := UserLoggedOut.Connect(func(any, map[string]any) error {
		loggedOut++
		return nil
	})
	defer disconnectOut()
	disconnectFailed := UserLoginFailed.Connect(func(_ any, kwargs map[string]any) error {
		failed++
		if kwargs["username"] != "signal-user" {
			t.Errorf("failed username = %v", kwargs["username"])
		}
		return nil
	})
	defer disconnectFailed()

	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) { LoginView(w, &web.Request{Request: r}) })
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) { LogoutView(w, &web.Request{Request: r}) })
	handler := manager.Middleware(Middleware(mux))

	login := func(password string) *httptest.ResponseRecorder {
		form := url.Values{"username": {"signal-user"}, "password": {password}}
		request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if recorder := login("pw"); recorder.Code != http.StatusFound {
		t.Fatalf("login = %d", recorder.Code)
	}
	if loggedIn != 1 {
		t.Fatalf("logged in = %d", loggedIn)
	}
	cookie := recorderCookie(login("pw"))
	if recorder := login("wrong"); recorder.Code != http.StatusOK {
		t.Fatalf("failed login = %d", recorder.Code)
	}
	if failed != 1 {
		t.Fatalf("failed = %d", failed)
	}
	logout := httptest.NewRequest(http.MethodPost, "/logout", nil)
	logout.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, logout)
	if loggedOut != 1 {
		t.Fatalf("logged out = %d", loggedOut)
	}
}

func recorderCookie(recorder *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" {
			return cookie
		}
	}
	return nil
}

func TestUserManagerPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL auth tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := orm.SetDatabase(pool)
	defer restore()
	if err := Install(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, "DELETE FROM auth_user WHERE username = 'PG Manager'")
	user, err := Users.CreateUser(ctx, "  PG Manager  ", "PG@Example.COM", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "PG Manager" || user.Email != "pg@example.com" {
		t.Fatalf("user = %+v", user)
	}
	found, err := Users.GetByEmail(ctx, "PG@EXAMPLE.COM")
	if err != nil || found.ID != user.ID {
		t.Fatalf("found = %+v, %v", found, err)
	}
	if authenticated, err := Authenticate(ctx, "PG Manager", "Pass1234!"); err != nil || authenticated == nil {
		t.Fatalf("authenticate = %v, %v", authenticated, err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if _, offset := user.LastLogin.Zone(); user.LastLogin == nil || offset != 0 {
		t.Fatalf("last login = %v", user.LastLogin)
	}
}
