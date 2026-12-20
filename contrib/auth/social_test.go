package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/oauth"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func socialTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "social-access", "token_type": "Bearer", "expires_in": 3600,
			})
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer social-access" {
				http.Error(w, "missing token", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub": "subject-1", "email": "Social@Example.com",
				"email_verified": true, "name": "Social User", "preferred_username": "social",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestSocialLoginFlow(t *testing.T) {
	connection, ctx := setup(t)
	server := socialTestServer(t)
	provider := NewOIDCSocialProvider("test", oauth.Config{
		ClientID: "client", ClientSecret: "secret",
		RedirectURL: "http://example.test/accounts/login/test/callback/",
		AuthURL:     server.URL + "/auth", TokenURL: server.URL + "/token",
		UserInfoURL: server.URL + "/userinfo",
	})
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	start, callback := SocialLoginHandlers(SocialLoginOptions{Provider: provider})
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) { start(w, &web.Request{Request: r}) })
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) { callback(w, &web.Request{Request: r}) })
	handler := manager.Middleware(Middleware(mux))

	startRequest := httptest.NewRequest(http.MethodGet, "/start?next=/dashboard", nil)
	startRecorder := httptest.NewRecorder()
	handler.ServeHTTP(startRecorder, startRequest)
	if startRecorder.Code != http.StatusFound {
		t.Fatalf("start status = %d", startRecorder.Code)
	}
	location, err := url.Parse(startRecorder.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := location.Query().Get("state")
	if state == "" || location.Query().Get("code_challenge") == "" || location.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization redirect = %q", location.String())
	}
	var stateCookie *http.Cookie
	for _, cookie := range startRecorder.Result().Cookies() {
		if cookie.Name == SocialStateCookieName("test") {
			stateCookie = cookie
		}
	}
	if stateCookie == nil || !stateCookie.HttpOnly || stateCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie = %+v", stateCookie)
	}

	callbackRequest := httptest.NewRequest(http.MethodGet, "/callback?code=code-1&state="+url.QueryEscape(state), nil)
	callbackRequest.AddCookie(stateCookie)
	callbackRecorder := httptest.NewRecorder()
	handler.ServeHTTP(callbackRecorder, callbackRequest)
	if callbackRecorder.Code != http.StatusFound || callbackRecorder.Header().Get("Location") != "/dashboard" {
		t.Fatalf("callback = %d location=%q body=%s", callbackRecorder.Code, callbackRecorder.Header().Get("Location"), callbackRecorder.Body.String())
	}
	user, err := findUserByEmailAddress(ctx, "social@example.com")
	if user == nil || user.Username != "social" || user.HasUsablePassword() {
		t.Fatalf("created user = %+v, %v", user, err)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range callbackRecorder.Result().Cookies() {
		if cookie.Name == "sessionid" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("social login did not create a session")
	}
	values, found, err := store.Load(ctx, sessionCookie.Value)
	if err != nil || !found || values[SessionKey] != UserIDString(user.ID) {
		t.Fatalf("session = %v, %v", values, err)
	}

	// A missing state cookie is rejected.
	badRequest := httptest.NewRequest(http.MethodGet, "/callback?code=code-1&state="+url.QueryEscape(state), nil)
	badRecorder := httptest.NewRecorder()
	handler.ServeHTTP(badRecorder, badRequest)
	if badRecorder.Code != http.StatusBadRequest {
		t.Fatalf("missing state = %d", badRecorder.Code)
	}
	// A mismatched state is rejected.
	mismatch := httptest.NewRequest(http.MethodGet, "/callback?code=code-1&state=other", nil)
	mismatch.AddCookie(stateCookie)
	mismatchRecorder := httptest.NewRecorder()
	handler.ServeHTTP(mismatchRecorder, mismatch)
	if mismatchRecorder.Code != http.StatusBadRequest {
		t.Fatalf("mismatched state = %d", mismatchRecorder.Code)
	}
}

func TestSocialLoginRestrictions(t *testing.T) {
	connection, ctx := setup(t)
	server := socialTestServer(t)
	provider := NewOIDCSocialProvider("test", oauth.Config{
		ClientID: "client", ClientSecret: "secret",
		RedirectURL: "http://example.test/callback",
		AuthURL:     server.URL + "/auth", TokenURL: server.URL + "/token",
		UserInfoURL: server.URL + "/userinfo",
	})
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	newHandler := func(options SocialLoginOptions) http.Handler {
		options.Provider = provider
		start, callback := SocialLoginHandlers(options)
		mux := http.NewServeMux()
		mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) { start(w, &web.Request{Request: r}) })
		mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) { callback(w, &web.Request{Request: r}) })
		return manager.Middleware(Middleware(mux))
	}
	run := func(handler http.Handler) *httptest.ResponseRecorder {
		startRecorder := httptest.NewRecorder()
		handler.ServeHTTP(startRecorder, httptest.NewRequest(http.MethodGet, "/start", nil))
		location, _ := url.Parse(startRecorder.Header().Get("Location"))
		var stateCookie *http.Cookie
		for _, cookie := range startRecorder.Result().Cookies() {
			if cookie.Name == SocialStateCookieName("test") {
				stateCookie = cookie
			}
		}
		request := httptest.NewRequest(http.MethodGet, "/callback?code=c&state="+url.QueryEscape(location.Query().Get("state")), nil)
		request.AddCookie(stateCookie)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	rejected := run(newHandler(SocialLoginOptions{AllowedEmailDomains: []string{"other.example"}}))
	if rejected.Code != http.StatusForbidden {
		t.Fatalf("domain rejection = %d %s", rejected.Code, rejected.Body.String())
	}
	// No user was created by the rejected attempt.
	if user, err := findUserByEmailAddress(ctx, "social@example.com"); err != nil || user != nil {
		t.Fatalf("rejected social login created user = %+v, %v", user, err)
	}
	redirected := run(newHandler(SocialLoginOptions{ErrorURL: "/login/?error=social", AllowedEmailDomains: []string{"other.example"}}))
	if redirected.Code != http.StatusFound || redirected.Header().Get("Location") != "/login/?error=social" {
		t.Fatalf("error redirect = %d %q", redirected.Code, redirected.Header().Get("Location"))
	}
	disabled := run(newHandler(SocialLoginOptions{DisableUserCreation: true}))
	if disabled.Code != http.StatusForbidden {
		t.Fatalf("disabled creation = %d", disabled.Code)
	}
	providerErrorStart, callback := SocialLoginHandlers(SocialLoginOptions{Provider: provider, ErrorURL: "/error"})
	_ = providerErrorStart
	callbackRecorder := httptest.NewRecorder()
	callback(callbackRecorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/callback?error=access_denied", nil)})
	if callbackRecorder.Code != http.StatusFound || callbackRecorder.Header().Get("Location") != "/error" {
		t.Fatalf("provider error = %d %q", callbackRecorder.Code, callbackRecorder.Header().Get("Location"))
	}
}

func TestSocialHelpers(t *testing.T) {
	user := socialUserFromClaims(map[string]any{
		"sub": 123, "email": "Person@Example.com", "email_verified": true,
	})
	if user.Subject != "123" || user.Email != "person@example.com" || user.Username != "person" || !user.EmailVerified {
		t.Fatalf("social user = %+v", user)
	}
	if !socialEmailAllowed("a@example.com", nil) || socialEmailAllowed("a@example.com", []string{"other.com"}) || !socialEmailAllowed("a@Example.com", []string{"example.com"}) {
		t.Fatal("email domain policy is wrong")
	}
	if socialSecure(httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatal("plain HTTP request marked secure")
	}
	request := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	if !socialSecure(request) {
		t.Fatal("HTTPS request not marked secure")
	}
	github := GitHubProvider("id", "secret", "http://example.com/callback")
	if github.Name != "github" || github.FetchUserFunc == nil || !strings.Contains(github.OAuth.Config.AuthURL, "github.com") {
		t.Fatalf("GitHub provider = %+v", github)
	}
	google := GoogleProvider("id", "secret", "http://example.com/callback")
	if google.Name != "google" || len(google.OAuth.Config.Scopes) != 3 {
		t.Fatalf("Google provider = %+v", google)
	}
}
