package middleware

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func runSecurity(t *testing.T, security Security, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	handler := security.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestSecurityDefaults(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "http://example.com/path?q=1", nil)
	recorder := runSecurity(t, Security{}, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := recorder.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("frame options = %q", got)
	}
	if got := recorder.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("referrer = %q", got)
	}
	if got := recorder.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("unexpected HSTS = %q", got)
	}
}

func TestSecurityHSTSAndSSLRedirect(t *testing.T) {
	security := Security{
		HSTSSeconds: 31536000, HSTSIncludeSubdomains: true, HSTSPreload: true,
		SSLRedirect: true, SSLRedirectStatus: http.StatusPermanentRedirect,
		SSLRedirectExempt: []string{"/health"},
	}
	plain := httptest.NewRequest(http.MethodGet, "http://example.com/path?q=1", nil)
	recorder := runSecurity(t, security, plain)
	if recorder.Code != http.StatusPermanentRedirect {
		t.Fatalf("redirect status = %d", recorder.Code)
	}
	if got := recorder.Header().Get("Location"); got != "https://example.com/path?q=1" {
		t.Errorf("location = %q", got)
	}

	exempt := httptest.NewRequest(http.MethodGet, "http://example.com/health", nil)
	recorder = runSecurity(t, security, exempt)
	if recorder.Code != http.StatusOK {
		t.Fatalf("exempt status = %d", recorder.Code)
	}

	secure := httptest.NewRequest(http.MethodGet, "https://example.com/path", nil)
	secure.TLS = &tls.ConnectionState{}
	recorder = runSecurity(t, security, secure)
	if recorder.Code != http.StatusOK {
		t.Fatalf("secure status = %d", recorder.Code)
	}
	want := "max-age=31536000; includeSubDomains; preload"
	if got := recorder.Header().Get("Strict-Transport-Security"); got != want {
		t.Errorf("HSTS = %q, want %q", got, want)
	}

	forwarded := httptest.NewRequest(http.MethodGet, "http://example.com/path", nil)
	forwarded.Header.Set("X-Forwarded-Proto", "https")
	recorder = runSecurity(t, security, forwarded)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Strict-Transport-Security") == "" {
		t.Errorf("forwarded proto = %d, %q", recorder.Code, recorder.Header().Get("Strict-Transport-Security"))
	}
}

func TestSecurityHeaderOverrides(t *testing.T) {
	security := NewSecurity(SecurityOptions{
		XFrameOptions:             "SAMEORIGIN",
		ReferrerPolicy:            "no-referrer",
		ContentSecurityPolicy:     "default-src 'self'",
		DisableContentTypeNosniff: true,
	})
	request := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	recorder := runSecurity(t, security, request)
	if got := recorder.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("frame options = %q", got)
	}
	if got := recorder.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("referrer = %q", got)
	}
	if got := recorder.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("CSP = %q", got)
	}
	if got := recorder.Header().Get("X-Content-Type-Options"); got != "" {
		t.Errorf("nosniff = %q", got)
	}

	omitted := NewSecurity(SecurityOptions{XFrameOptions: "-", ReferrerPolicy: "-"})
	recorder = runSecurity(t, omitted, request)
	if recorder.Header().Get("X-Frame-Options") != "" || recorder.Header().Get("Referrer-Policy") != "" {
		t.Errorf("headers were not omitted: %v", recorder.Header())
	}
}

func TestSecurityRedirectPreservesQuery(t *testing.T) {
	security := Security{SSLRedirect: true}
	values := url.Values{"a": {"1"}, "b": {"two words"}}
	request := httptest.NewRequest(http.MethodGet, "http://example.com/path?"+values.Encode(), nil)
	recorder := runSecurity(t, security, request)
	if recorder.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d", recorder.Code)
	}
	location := recorder.Header().Get("Location")
	parsed, err := url.Parse(location)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "example.com" || parsed.Query().Get("b") != "two words" {
		t.Fatalf("location = %q, %v", location, err)
	}
}

func TestSecurityCSPNonce(t *testing.T) {
	security := NewSecurity(SecurityOptions{
		ContentSecurityPolicy: "default-src 'self'; script-src 'nonce-{{nonce}}'",
	})
	var seen []string
	handler := security.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, CSPNonce(r))
		w.WriteHeader(http.StatusOK)
	}))
	for i := 0; i < 2; i++ {
		request := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		policy := recorder.Header().Get("Content-Security-Policy")
		if strings.Contains(policy, "{{nonce}}") || strings.Contains(policy, "$NONCE") {
			t.Fatalf("CSP nonce was not substituted: %q", policy)
		}
		if seen[i] == "" || !strings.Contains(policy, "'nonce-"+seen[i]+"'") {
			t.Fatalf("CSP nonce = %q, policy = %q", seen[i], policy)
		}
	}
	if seen[0] == seen[1] {
		t.Fatal("CSP nonce was reused across requests")
	}
}
