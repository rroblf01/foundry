package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/oauth"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestSocialLoginOIDCIntegration(t *testing.T) {
	issuer := strings.TrimRight(os.Getenv("TEST_OIDC_ISSUER"), "/")
	if issuer == "" {
		testenv.Skip(t, "TEST_OIDC_ISSUER", "set TEST_OIDC_ISSUER to run mock-oauth2-server OIDC integration")
	}
	connection, ctx := setup(t)
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	var start, callback web.Handler
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		start(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		callback(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	server := httptest.NewServer(manager.Middleware(Middleware(mux)))
	defer server.Close()
	redirectURL := server.URL + "/callback"
	discovered, err := oauth.Discover(ctx, issuer, "client", "secret", redirectURL, "openid", "email", "profile")
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	provider := NewSocialProvider("oidcmock", discovered)
	start, callback = SocialLoginHandlers(SocialLoginOptions{
		Provider:   provider,
		SuccessURL: "/dashboard",
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Jar:     jar,
		Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	startResponse, err := client.Get(server.URL + "/start?next=/dashboard")
	if err != nil {
		t.Fatalf("start request: %v", err)
	}
	startBody, _ := io.ReadAll(startResponse.Body)
	startResponse.Body.Close()
	if startResponse.StatusCode != http.StatusFound {
		t.Fatalf("start status = %d body=%s", startResponse.StatusCode, startBody)
	}
	authorizeURL, err := url.Parse(startResponse.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := authorizeURL.Query().Get("state")
	if !strings.Contains(authorizeURL.Path, "/default/authorize") || state == "" ||
		authorizeURL.Query().Get("code_challenge") == "" || authorizeURL.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization URL = %s", authorizeURL)
	}

	authorizeResponse, err := client.Get(authorizeURL.String())
	if err != nil {
		t.Fatalf("authorize GET: %v", err)
	}
	authorizeBody, _ := io.ReadAll(authorizeResponse.Body)
	authorizeResponse.Body.Close()
	if authorizeResponse.StatusCode != http.StatusOK || !strings.Contains(string(authorizeBody), `name="username"`) {
		t.Fatalf("mock login page status=%d body=%s", authorizeResponse.StatusCode, authorizeBody)
	}
	claims, err := json.Marshal(map[string]any{
		"email":              "oidc-user@example.test",
		"email_verified":     true,
		"name":               "OIDC Real User",
		"preferred_username": "oidcreal",
	})
	if err != nil {
		t.Fatal(err)
	}
	loginResponse, err := client.PostForm(authorizeURL.String(), url.Values{
		"username": {"alice"},
		"claims":   {string(claims)},
	})
	if err != nil {
		t.Fatalf("login POST: %v", err)
	}
	loginBody, _ := io.ReadAll(loginResponse.Body)
	loginResponse.Body.Close()
	if loginResponse.StatusCode != http.StatusFound {
		t.Fatalf("login status = %d body=%s", loginResponse.StatusCode, loginBody)
	}
	callbackURL, err := url.Parse(loginResponse.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(callbackURL.String(), redirectURL) || callbackURL.Query().Get("code") == "" || callbackURL.Query().Get("state") != state {
		t.Fatalf("callback redirect = %s", callbackURL)
	}
	callbackResponse, err := client.Get(callbackURL.String())
	if err != nil {
		t.Fatalf("callback GET: %v", err)
	}
	callbackBody, _ := io.ReadAll(callbackResponse.Body)
	callbackResponse.Body.Close()
	if callbackResponse.StatusCode != http.StatusFound || callbackResponse.Header.Get("Location") != "/dashboard" {
		t.Fatalf("callback status=%d location=%q body=%s", callbackResponse.StatusCode,
			callbackResponse.Header.Get("Location"), callbackBody)
	}
	user, err := findUserByEmailAddress(ctx, "oidc-user@example.test")
	if err != nil || user == nil {
		t.Fatalf("OIDC user = %+v, err=%v", user, err)
	}
	if user.Username != "oidcreal" || user.FirstName != "OIDC" || user.LastName != "Real User" || user.HasUsablePassword() {
		t.Fatalf("OIDC user fields = %+v", user)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range callbackResponse.Cookies() {
		if cookie.Name == "sessionid" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("OIDC login did not set a session cookie")
	}
	values, found, err := store.Load(ctx, sessionCookie.Value)
	if err != nil || !found || values[SessionKey] != UserIDString(user.ID) || values[SessionBackendKey] != "auth.social" {
		t.Fatalf("OIDC session = %v, found=%v, err=%v", values, found, err)
	}
}
