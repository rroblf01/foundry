package auth

import (
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"strings"
	"testing"
)

func TestLDAPBackendIntegration(t *testing.T) {
	ldapURL := os.Getenv("TEST_LDAP_URL")
	baseDN := os.Getenv("TEST_LDAP_BASE_DN")
	if ldapURL == "" || baseDN == "" {
		testenv.Skip(t, "TEST_LDAP_URL,TEST_LDAP_BASE_DN", "set TEST_LDAP_URL and TEST_LDAP_BASE_DN to run OpenLDAP integration")
	}
	_, ctx := setup(t)
	username := os.Getenv("TEST_LDAP_USERNAME")
	if username == "" {
		username = "alice"
	}
	password := os.Getenv("TEST_LDAP_PASSWORD")
	if password == "" {
		password = "secret"
	}
	backend := NewLDAPBackend(LDAPConfig{
		URL:                 ldapURL,
		BaseDN:              baseDN,
		BindDN:              os.Getenv("TEST_LDAP_BIND_DN"),
		BindPassword:        os.Getenv("TEST_LDAP_BIND_PASSWORD"),
		UserFilterAttribute: "uid",
		AutoCreateUser:      true,
	})
	user, err := backend.Authenticate(ctx, Credentials{Username: username, Password: password})
	if err != nil {
		t.Fatalf("LDAP Authenticate: %v", err)
	}
	if user == nil || user.Username != username || user.HasUsablePassword() || user.LastLogin == nil {
		t.Fatalf("LDAP user = %+v", user)
	}
	expectedEmail := os.Getenv("TEST_LDAP_EMAIL")
	if expectedEmail == "" {
		expectedEmail = username + "@example.com"
	}
	if user.Email != expectedEmail {
		t.Fatalf("LDAP email = %q, want %q", user.Email, expectedEmail)
	}
	if user.FirstName == "" || user.LastName == "" {
		t.Fatalf("LDAP names not populated: %+v", user)
	}
	if rejected, err := backend.Authenticate(ctx, Credentials{Username: username, Password: "wrong-password"}); err != nil || rejected != nil {
		t.Fatalf("wrong LDAP password = %+v, %v", rejected, err)
	}
	if rejected, err := backend.Authenticate(ctx, Credentials{Username: "missing-user", Password: password}); err != nil || rejected != nil {
		t.Fatalf("missing LDAP user = %+v, %v", rejected, err)
	}
	if directFormat := os.Getenv("TEST_LDAP_USER_DN_FORMAT"); directFormat != "" {
		directUser := os.Getenv("TEST_LDAP_DIRECT_USERNAME")
		if directUser == "" {
			directUser = "bob"
		}
		directPassword := os.Getenv("TEST_LDAP_DIRECT_PASSWORD")
		if directPassword == "" {
			directPassword = "secret"
		}
		direct := NewLDAPBackend(LDAPConfig{
			URL:            ldapURL,
			UserDNFormat:   directFormat,
			AutoCreateUser: false,
		})
		// Direct bind succeeds for a directory entry; without AutoCreateUser
		// and no local account, no local session user is returned.
		if directUserResult, err := direct.Authenticate(ctx, Credentials{
			Username: directUser, Password: directPassword,
		}); err != nil || directUserResult != nil {
			t.Fatalf("direct DN bind without local user = %+v, %v", directUserResult, err)
		}
		direct.Config.AutoCreateUser = true
		created, err := direct.Authenticate(ctx, Credentials{Username: directUser, Password: directPassword})
		if err != nil || created == nil || !strings.EqualFold(created.Username, directUser) {
			t.Fatalf("direct DN auto-created user = %+v, %v", created, err)
		}
	}
}
