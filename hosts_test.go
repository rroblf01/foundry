package foundry

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestHostAllowed(t *testing.T) {
	cases := []struct {
		name     string
		settings *conf.Settings
		host     string
		want     bool
	}{
		{"nil settings", nil, "anything.test", true},
		{"production empty rejects", &conf.Settings{Debug: false}, "example.com", false},
		{"debug empty allows localhost", &conf.Settings{Debug: true}, "localhost:8000", true},
		{"debug empty allows ipv4", &conf.Settings{Debug: true}, "127.0.0.1:8000", true},
		{"debug empty allows ipv6", &conf.Settings{Debug: true}, "[::1]:8000", true},
		{"debug empty rejects external", &conf.Settings{Debug: true}, "example.com", false},
		{"exact host", &conf.Settings{AllowedHosts: []string{"example.com"}}, "example.com", true},
		{"case and port", &conf.Settings{AllowedHosts: []string{"example.com"}}, "EXAMPLE.com:443", true},
		{"trailing dot", &conf.Settings{AllowedHosts: []string{"example.com"}}, "example.com.", true},
		{"reject other", &conf.Settings{AllowedHosts: []string{"example.com"}}, "evil.example", false},
		{"wildcard subdomain apex", &conf.Settings{AllowedHosts: []string{".example.com"}}, "example.com", true},
		{"wildcard subdomain child", &conf.Settings{AllowedHosts: []string{".example.com"}}, "api.example.com:8443", true},
		{"wildcard subdomain suffix guard", &conf.Settings{AllowedHosts: []string{".example.com"}}, "notexample.com", false},
		{"star allows any", &conf.Settings{AllowedHosts: []string{"*"}}, "anything.test", true},
		{"ipv6 explicit", &conf.Settings{AllowedHosts: []string{"[::1]"}}, "[::1]:9000", true},
		{"empty host rejected", &conf.Settings{AllowedHosts: []string{"example.com"}}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hostAllowed(tc.settings, tc.host); got != tc.want {
				t.Fatalf("hostAllowed(%q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

func TestAllowedHostsHandlerRejectsBadHost(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := allowedHostsHandler(&conf.Settings{AllowedHosts: []string{"example.com"}}, next)

	allowed := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	handler.ServeHTTP(allowed, request)
	if allowed.Code != http.StatusOK {
		t.Fatalf("allowed host status = %d", allowed.Code)
	}

	rejected := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "http://evil.example/", nil)
	handler.ServeHTTP(rejected, request)
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("bad host status = %d, want 400", rejected.Code)
	}
}
