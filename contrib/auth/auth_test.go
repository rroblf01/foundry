package auth

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestHashers(t *testing.T) {
	hash, err := HashPasswordWith("secret", 1000)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != Algorithm || parts[1] != "1000" || len(parts[2]) != saltLength {
		t.Fatalf("hash = %q", hash)
	}
	if !IsPasswordHash(hash) {
		t.Error("IsPasswordHash = false")
	}
	if !CheckPassword(hash, "secret") {
		t.Error("correct password rejected")
	}
	if CheckPassword(hash, "wrong") {
		t.Error("wrong password accepted")
	}
	for _, malformed := range []string{"", "plain", "pbkdf2_sha256$bad$x$y", "md5$1$a$b", "pbkdf2_sha256$1000$salt$!!!"} {
		if CheckPassword(malformed, "secret") {
			t.Errorf("malformed hash %q accepted", malformed)
		}
	}
	other, err := HashPasswordWith("secret", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if other == hash {
		t.Error("hashes are not salted")
	}
}

func setup(t *testing.T) (*sqlite.DB, context.Context) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if err := Install(ctx, connection); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := Install(ctx, connection); err != nil {
		t.Fatalf("second install: %v", err)
	}
	return connection, ctx
}

func TestUsersAndAuthentication(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "alice", "alice@example.com", "s3cret")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if user.ID == 0 || !user.IsActive || user.IsSuperuser {
		t.Fatalf("user = %+v", user)
	}
	if user.Password == "s3cret" || !user.CheckPassword("s3cret") {
		t.Fatalf("password was not hashed")
	}
	if _, err := CreateUser(ctx, "alice", "other@example.com", "x"); err == nil {
		t.Error("duplicate username accepted")
	}

	authenticated, err := Authenticate(ctx, "alice", "s3cret")
	if err != nil || authenticated == nil {
		t.Fatalf("authenticate = %v, %v", authenticated, err)
	}
	if authenticated.LastLogin == nil {
		t.Error("LastLogin was not updated")
	}
	if wrong, err := Authenticate(ctx, "alice", "nope"); err != nil || wrong != nil {
		t.Errorf("wrong password = %v, %v", wrong, err)
	}
	if missing, err := Authenticate(ctx, "nobody", "x"); err != nil || missing != nil {
		t.Errorf("missing user = %v, %v", missing, err)
	}

	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if inactive, err := Authenticate(ctx, "alice", "s3cret"); err != nil || inactive != nil {
		t.Errorf("inactive user authenticated: %v, %v", inactive, err)
	}
}

func TestPermissions(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "bob", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	group := Group{Name: "Editors"}
	if err := orm.Create(ctx, &group); err != nil {
		t.Fatal(err)
	}
	permission := Permission{AppLabel: "blog", Codename: PermissionCodename("add", "post"), Name: "Can add post"}
	if err := orm.Create(ctx, &permission); err != nil {
		t.Fatal(err)
	}
	if err := group.Permissions.Add(ctx, &permission); err != nil {
		t.Fatalf("group permissions: %v", err)
	}
	if err := user.Groups.Add(ctx, &group); err != nil {
		t.Fatalf("user groups: %v", err)
	}

	allowed, err := user.HasPerm(ctx, "add_post")
	if err != nil || !allowed {
		t.Fatalf("group permission = %v, %v", allowed, err)
	}
	if denied, err := user.HasPerm(ctx, "delete_post"); err != nil || denied {
		t.Errorf("unexpected permission = %v, %v", denied, err)
	}

	direct := Permission{AppLabel: "blog", Codename: "change_post", Name: "Can change post"}
	if err := orm.Create(ctx, &direct); err != nil {
		t.Fatal(err)
	}
	if err := user.UserPermissions.Add(ctx, &direct); err != nil {
		t.Fatal(err)
	}
	if allowed, err := user.HasPerm(ctx, "change_post"); err != nil || !allowed {
		t.Errorf("direct permission = %v, %v", allowed, err)
	}

	user.IsSuperuser = true
	if allowed, err := user.HasPerm(ctx, "anything"); err != nil || !allowed {
		t.Errorf("superuser permission = %v, %v", allowed, err)
	}
}

func TestLoginFlow(t *testing.T) {
	connection, ctx := setup(t)
	user, err := CreateUser(ctx, "carol", "", "pw")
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
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		Logout(w, &web.Request{Request: r})
		w.Write([]byte("bye"))
	})
	handler := manager.Middleware(Middleware(mux))

	login := httptest.NewRequest(http.MethodGet, "/login", nil)
	loginRecorder := httptest.NewRecorder()
	handler.ServeHTTP(loginRecorder, login)
	if loginRecorder.Body.String() != "logged" {
		t.Fatalf("login = %q", loginRecorder.Body.String())
	}
	var cookie *http.Cookie
	for _, candidate := range loginRecorder.Result().Cookies() {
		if candidate.Name == "sessionid" && candidate.Value != "" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie after login")
	}

	who := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	who.AddCookie(cookie)
	whoRecorder := httptest.NewRecorder()
	handler.ServeHTTP(whoRecorder, who)
	if whoRecorder.Body.String() != "carol" {
		t.Fatalf("whoami = %q", whoRecorder.Body.String())
	}

	logout := httptest.NewRequest(http.MethodGet, "/logout", nil)
	logout.AddCookie(cookie)
	logoutRecorder := httptest.NewRecorder()
	handler.ServeHTTP(logoutRecorder, logout)
	if logoutRecorder.Body.String() != "bye" {
		t.Fatalf("logout = %q", logoutRecorder.Body.String())
	}

	after := httptest.NewRequest(http.MethodGet, "/whoami", nil)
	after.AddCookie(cookie)
	afterRecorder := httptest.NewRecorder()
	handler.ServeHTTP(afterRecorder, after)
	if afterRecorder.Body.String() != "anon" {
		t.Errorf("after logout = %q", afterRecorder.Body.String())
	}
}

func TestLoginRequiredAndLoginView(t *testing.T) {
	connection, ctx := setup(t)
	if _, err := CreateUser(ctx, "dana", "", "pw"); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)

	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		LoginView(w, &web.Request{Request: r})
	})
	mux.HandleFunc("/secret", func(w http.ResponseWriter, r *http.Request) {
		LoginRequired(func(w http.ResponseWriter, r *web.Request) {
			w.Write([]byte("secret"))
		})(w, &web.Request{Request: r})
	})
	handler := manager.Middleware(Middleware(mux))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/secret", nil))
	if recorder.Code != http.StatusFound {
		t.Fatalf("anonymous status = %d", recorder.Code)
	}
	location := recorder.Header().Get("Location")
	if !strings.HasPrefix(location, LoginURL+"?next=") {
		t.Errorf("redirect = %q", location)
	}

	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/login", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), "name=\"username\"") {
		t.Fatalf("login form = %d %q", get.Code, get.Body.String())
	}

	form := url.Values{"username": {"dana"}, "password": {"pw"}, "next": {"/secret"}}
	post := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRecorder := httptest.NewRecorder()
	handler.ServeHTTP(postRecorder, post)
	if postRecorder.Code != http.StatusFound || postRecorder.Header().Get("Location") != "/secret" {
		t.Fatalf("post login = %d %q", postRecorder.Code, postRecorder.Header().Get("Location"))
	}
	var cookie *http.Cookie
	for _, candidate := range postRecorder.Result().Cookies() {
		if candidate.Name == "sessionid" && candidate.Value != "" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie after login view")
	}

	secret := httptest.NewRequest(http.MethodGet, "/secret", nil)
	secret.AddCookie(cookie)
	secretRecorder := httptest.NewRecorder()
	handler.ServeHTTP(secretRecorder, secret)
	if secretRecorder.Code != http.StatusOK || secretRecorder.Body.String() != "secret" {
		t.Fatalf("secret = %d %q", secretRecorder.Code, secretRecorder.Body.String())
	}

	bad := url.Values{"username": {"dana"}, "password": {"wrong"}}
	badRequest := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(bad.Encode()))
	badRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRecorder := httptest.NewRecorder()
	handler.ServeHTTP(badRecorder, badRequest)
	if badRecorder.Code != http.StatusOK || !strings.Contains(badRecorder.Body.String(), "Invalid username or password") {
		t.Errorf("bad login = %d", badRecorder.Code)
	}
}

func TestLoginViewStyledPage(t *testing.T) {
	connection, _ := setup(t)
	store, err := sessions.NewDBStore(context.Background(), connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	handler := manager.Middleware(Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		LoginView(w, &web.Request{Request: r})
	})))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/accounts/login/?next=/admin/", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("login page = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{
		`name="viewport"`,
		`class="login-card"`,
		`prefers-color-scheme`,
		`name="username"`,
		`name="password"`,
		`name="csrfmiddlewaretoken"`,
		`action="/accounts/login/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("login page missing %q", want)
		}
	}
}

func TestCreateSuperuser(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateSuperuser(ctx, "root", "root@example.com", "admin")
	if err != nil {
		t.Fatalf("create superuser: %v", err)
	}
	if !user.IsSuperuser || !user.IsStaff || !user.CheckPassword("admin") {
		t.Fatalf("user = %+v", user)
	}
	if authenticated, err := Authenticate(ctx, "root", "admin"); err != nil || authenticated == nil {
		t.Fatalf("authenticate superuser = %v, %v", authenticated, err)
	}
	if allowed, err := user.HasPerm(ctx, "any_perm"); err != nil || !allowed {
		t.Errorf("superuser permission = %v, %v", allowed, err)
	}
}

func TestRemoveStaleContentTypes(t *testing.T) {
	connection, ctx := setup(t)
	stale := ContentType{AppLabel: "removedapp", ModelName: "gone"}
	if err := orm.Create(ctx, &stale); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &Permission{
		AppLabel: "removedapp", Codename: "add_gone", Name: "Can add gone",
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out, Settings: nil}
	if err := runRemoveStaleContentTypes(ctx, env, []string{"--noinput"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "removedapp.gone") {
		t.Fatalf("output = %q", out.String())
	}
	if _, err := orm.Objects[ContentType]().Filter("AppLabel", "removedapp").First(ctx); err == nil {
		t.Fatal("stale content type survived")
	}
	if _, err := orm.Objects[Permission]().Filter("AppLabel", "removedapp").First(ctx); err == nil {
		t.Fatal("stale permission survived")
	}
	_ = connection
	var check bytes.Buffer
	if err := runRemoveStaleContentTypes(ctx, &cli.Env{Out: &check}, []string{"--noinput"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(check.String(), "No stale content types") {
		t.Fatalf("second run = %q", check.String())
	}
}
