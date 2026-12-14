package postgres

import (
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v2/db"
)

type dialect struct{}

func (dialect) Name() string { return "postgres" }

func (dialect) Placeholder(n int) string { return "$" + strconv.Itoa(n) }

func (dialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (dialect) SupportsReturning() bool { return true }

func (dialect) LikeOperator(insensitive bool) string {
	if insensitive {
		return "ILIKE"
	}
	return "LIKE"
}

var _ db.Dialect = dialect{}
