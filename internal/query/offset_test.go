package query_test

import (
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// MySQL rejects OFFSET without LIMIT.
func TestMySQLOffsetWithoutLimit(t *testing.T) {
	text, _, err := query.Compile(mysql.Dialect{}, &query.Select{From: query.Table{Name: "t"}, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, " LIMIT 18446744073709551615 OFFSET 2") {
		t.Fatalf("sql = %s", text)
	}
}
