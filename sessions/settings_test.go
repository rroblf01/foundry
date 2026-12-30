package sessions

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestCookieSettingsApplyToManagersBuiltEarlier(t *testing.T) {
	conf.Reset()
	defer conf.Reset()
	manager := NewCookieManager("secret") // before Configure, as in projects
	err := conf.Configure(conf.Settings{
		SecretKey:         "0123456789012345678901234567890123",
		Databases:         map[string]conf.Database{"default": {Engine: "sqlite", Name: "x.db"}},
		SessionCookieName: "sid", SessionCookieAge: time.Hour, SessionCookieSecure: true,
		SessionCookieSameSite: "Strict", SessionCookieDomain: "example.com",
		SessionSaveEveryRequest: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			FromContext(r).Set("a", 1)
		}
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/set", nil))
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v", cookies)
	}
	got := cookies[0]
	if got.Name != "sid" || got.MaxAge != 3600 || !got.Secure || got.SameSite != http.SameSiteStrictMode || got.Domain != "example.com" {
		t.Fatalf("cookie = %+v", got)
	}
	// An unchanged session is renewed.
	request := httptest.NewRequest("GET", "/", nil)
	request.AddCookie(got)
	renewed := httptest.NewRecorder()
	handler.ServeHTTP(renewed, request)
	if len(renewed.Result().Cookies()) != 1 {
		t.Fatal("session was not renewed")
	}
}
