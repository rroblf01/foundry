package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/web"
)

func withLoginLimit(t *testing.T, limit int, window time.Duration) {
	t.Helper()
	previous, ok := conf.Lookup()
	if ok {
		t.Cleanup(func() { _ = conf.Configure(*previous) })
	} else {
		t.Cleanup(conf.Reset)
	}
	if err := conf.Configure(conf.Settings{
		SecretKey: strings.Repeat("a", 32), Debug: true,
		Databases:      map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
		LoginRateLimit: limit, LoginRateWindow: window,
	}); err != nil {
		t.Fatal(err)
	}
	ResetLoginLimiter()
}

func TestLoginViewRateLimit(t *testing.T) {
	withLoginLimit(t, 2, time.Hour)
	_, ctx := setup(t)
	if _, err := CreateUser(ctx, "alice", "alice@example.com", "s3cret"); err != nil {
		t.Fatal(err)
	}
	post := func() *httptest.ResponseRecorder {
		form := url.Values{"username": {"alice"}, "password": {"wrong"}}
		request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		LoginView(recorder, &web.Request{Request: request})
		return recorder
	}
	for i := 0; i < 2; i++ {
		if body := post().Body.String(); !strings.Contains(body, "Invalid username or password") {
			t.Fatalf("attempt %d body = %s", i, body)
		}
	}
	if body := post().Body.String(); !strings.Contains(body, "Too many login attempts") {
		t.Fatalf("limited body = %s", body)
	}
	ResetLoginLimiter()
	if body := post().Body.String(); !strings.Contains(body, "Invalid username or password") {
		t.Fatalf("reset body = %s", body)
	}
}

func TestLoginLimiterKeyIncludesRemoteAddress(t *testing.T) {
	withLoginLimit(t, 1, time.Hour)
	request := httptest.NewRequest(http.MethodPost, "/login", nil)
	request.RemoteAddr = "192.0.2.1:1000"
	other := httptest.NewRequest(http.MethodPost, "/login", nil)
	other.RemoteAddr = "192.0.2.2:1000"
	if !allowLoginAttempt(request, "alice") {
		t.Fatal("first attempt rejected")
	}
	recordLoginFailure(request, "alice")
	if allowLoginAttempt(request, "alice") {
		t.Fatal("limit not applied to the same address")
	}
	if !allowLoginAttempt(other, "alice") {
		t.Fatal("limit leaked to another address")
	}
}
