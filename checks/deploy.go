package checks

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v2/conf"
)

func init() {
	Register([]string{"deploy"}, deployChecks)
}

// deployChecks implements the subset of Django's deployment checks that maps
// onto Foundry settings. They are only run by `check --deploy`.
func deployChecks(_ context.Context, settings *conf.Settings) []Check {
	if settings == nil {
		return nil
	}
	var results []Check
	if settings.Debug {
		results = append(results, Check{
			ID:      "security.W018",
			Level:   Warning,
			Message: "You should not have DEBUG set to True in deployment.",
			Hint:    "Set Debug to false in production.",
		})
	}
	if len(strings.TrimSpace(settings.SecretKey)) < 50 {
		results = append(results, Check{
			ID:      "security.W009",
			Level:   Warning,
			Message: "SECRET_KEY has less than 50 characters, less than 5 unique characters, or it is prefixed with 'django-insecure-' indicating that it was generated automatically.",
			Hint:    "Generate a long random secret key.",
		})
	}
	if len(settings.AllowedHosts) == 0 {
		results = append(results, Check{
			ID:      "security.W020",
			Level:   Warning,
			Message: "ALLOWED_HOSTS must not be empty in deployment.",
			Hint:    "List the host names the site serves.",
		})
	}
	if settings.SecurityHSTSSeconds <= 0 {
		results = append(results, Check{
			ID:      "security.W004",
			Level:   Warning,
			Message: "You have not set a value for the SECURE_HSTS_SECONDS setting.",
			Hint:    "Set SecurityHSTSSeconds to enable HTTP Strict Transport Security.",
		})
	} else if !settings.SecurityHSTSIncludeSubdomains {
		results = append(results, Check{
			ID:      "security.W005",
			Level:   Warning,
			Message: "You have not set SECURE_HSTS_INCLUDE_SUBDOMAINS to True.",
			Hint:    "Enable SecurityHSTSIncludeSubdomains.",
		})
	}
	if !settings.SessionCookieSecure {
		results = append(results, Check{
			ID:      "security.W012",
			Level:   Warning,
			Message: "SESSION_COOKIE_SECURE is not set to True.",
			Hint:    "Enable SessionCookieSecure in production.",
		})
	}
	if !settings.CSRFCookieSecure {
		results = append(results, Check{
			ID:      "security.W016",
			Level:   Warning,
			Message: "CSRF_COOKIE_SECURE is not set to True.",
			Hint:    "Enable CSRFCookieSecure in production.",
		})
	}
	if !settings.SecuritySSLRedirect {
		results = append(results, Check{
			ID:      "security.W008",
			Level:   Warning,
			Message: "Your SECURE_SSL_REDIRECT setting is not set to True.",
			Hint:    "Enable SecuritySSLRedirect to redirect HTTP to HTTPS.",
		})
	}
	if strings.TrimSpace(settings.SecurityContentSecurityPolicy) == "" {
		results = append(results, Check{
			ID:      "security.W021",
			Level:   Warning,
			Message: "You have not set a Content-Security-Policy header.",
			Hint:    "Set SecurityContentSecurityPolicy.",
		})
	}
	return results
}
