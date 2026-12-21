package auth

import (
	"strings"
	"testing"
)

func TestSafeNextRejectsRedirectBypasses(t *testing.T) {
	valid := []string{"/", "/admin/", "/admin/?next=1#section", "/accounts/login/"}
	for _, next := range valid {
		if got := safeNext(next); got != next {
			t.Errorf("safeNext(%q) = %q, want unchanged", next, got)
		}
	}
	for _, next := range []string{
		"", "https://evil.example/", "//evil.example/", `/\evil.example/`,
		"/\\evil.example/", "/\tevil", "/ok\r\nLocation: https://evil.example/",
		"javascript:alert(1)", "http://evil.example", "/%5cevil.example/",
	} {
		if got := safeNext(next); got != "" {
			t.Errorf("safeNext(%q) = %q, want rejection", next, got)
		}
	}
}

func TestLDAPFilterNestingLimit(t *testing.T) {
	filter := strings.Repeat("(&", 40) + "(uid=alice)" + strings.Repeat(")", 40)
	if _, err := encodeLDAPFilter(filter); err == nil {
		t.Fatal("deeply nested LDAP filter accepted")
	}
	if _, err := encodeLDAPFilter("(uid=alice)"); err != nil {
		t.Fatalf("simple filter rejected: %v", err)
	}
}

func TestSAMLXMLNestingLimit(t *testing.T) {
	depth := 200
	xmlText := strings.Repeat("<a>", depth) + strings.Repeat("</a>", depth)
	if _, err := parseSAMLXML([]byte(xmlText)); err == nil {
		t.Fatal("deeply nested SAML XML accepted")
	}
}
