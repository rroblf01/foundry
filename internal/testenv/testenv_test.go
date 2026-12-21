package testenv

import "testing"

func TestRequired(t *testing.T) {
	cases := []struct {
		requirement string
		configured  string
		want        bool
	}{
		{"TEST_DATABASE_URL", "", false},
		{"TEST_DATABASE_URL", "TEST_DATABASE_URL", true},
		{"TEST_DATABASE_URL", "TEST_POSTGIS_URL,TEST_DATABASE_URL", true},
		{"TEST_DATABASE_URL", "TEST_MYSQL_URL TEST_MYSQL_ADMIN_URL", false},
		{"TEST_LDAP_URL,TEST_LDAP_BASE_DN", "TEST_LDAP_BASE_DN", true},
		{"TEST_LDAP_URL,TEST_LDAP_BASE_DN", "TEST_DATABASE_URL", false},
	}
	for _, tc := range cases {
		if got := Required(tc.requirement, tc.configured); got != tc.want {
			t.Errorf("Required(%q, %q) = %v, want %v", tc.requirement, tc.configured, got, tc.want)
		}
	}
}
