package foundry

import (
	"net"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
)

// allowedHostsHandler rejects requests whose Host header is not permitted by
// Settings.AllowedHosts. In debug mode an empty list falls back to the local
// hosts, matching conf.Settings normalization.
func allowedHostsHandler(settings *conf.Settings, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(settings, r.Host) {
			http.Error(w, "Bad Request (Invalid Host)", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hostAllowed(settings *conf.Settings, host string) bool {
	if settings == nil {
		return true
	}
	allowed := settings.AllowedHosts
	if len(allowed) == 0 && settings.Debug {
		allowed = []string{"localhost", "127.0.0.1", "[::1]"}
	}
	if len(allowed) == 0 {
		return false
	}
	normalized := normalizeHost(host)
	if normalized == "" {
		return false
	}
	for _, entry := range allowed {
		pattern := strings.ToLower(strings.TrimSpace(entry))
		if pattern == "*" {
			return true
		}
		pattern = strings.TrimSuffix(pattern, ".")
		pattern = strings.Trim(pattern, "[]")
		if pattern == "" {
			continue
		}
		if strings.HasPrefix(pattern, ".") {
			suffix := pattern
			if normalized == suffix[1:] || strings.HasSuffix(normalized, suffix) {
				return true
			}
			continue
		}
		if normalized == pattern {
			return true
		}
	}
	return false
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	return strings.ToLower(host)
}
