package postgres

import (
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/db"
)

type dialect struct{}

func (dialect) Name() string { return "postgres" }

func (dialect) Placeholder(n int) string { return "$" + strconv.Itoa(n) }

func (dialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (dialect) SupportsReturning() bool { return true }

var _ db.Dialect = dialect{}
