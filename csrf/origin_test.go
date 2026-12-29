package csrf

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOriginVerification(t *testing.T) {
	SetTrustedOrigins([]string{"https://trusted.test", "https://*.apps.test"})
	defer SetTrustedOrigins(nil)
	handler := Protect(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, tc := range []struct {
		origin string
		secure bool
		want   int
	}{
		{"", false, 200},
		{"http://example.com", false, 200},
		{"https://example.com", true, 200},
		{"https://example.com", false, 200},
		{"http://example.com", true, 403},
		{"https://evil.test", false, 403},
		{"null", false, 403},
		{"https://trusted.test", true, 200},
		{"https://a.apps.test", true, 200},
		{"http://a.apps.test", true, 403},
		{"https://evilapps.test", true, 403},
	} {
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.AddCookie(&http.Cookie{Name: CookieName, Value: "token"})
		request.Header.Set(HeaderName, "token")
		if tc.origin != "" {
			request.Header.Set("Origin", tc.origin)
		}
		if tc.secure {
			request.TLS = &tls.ConnectionState{}
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != tc.want {
			t.Errorf("origin %q secure=%v: %d, want %d", tc.origin, tc.secure, recorder.Code, tc.want)
		}
	}
}
