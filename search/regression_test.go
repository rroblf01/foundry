package search

import (
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/orm"
)

// mysqlRecorder poses as MySQL and checks the arguments of each query.
type mysqlRecorder struct {
	db.DB
	t *testing.T
}

type mysqlDialect struct{ db.Dialect }

func (mysqlDialect) Name() string { return "mysql" }

func (r mysqlRecorder) Dialect() db.Dialect { return mysqlDialect{r.DB.Dialect()} }

func (r mysqlRecorder) Query(ctx context.Context, statement string, args ...any) (db.Rows, error) {
	if marks := strings.Count(statement, "?"); marks != len(args) {
		r.t.Errorf("%d placeholders and %d arguments in %s", marks, len(args), statement)
	}
	return r.DB.Query(ctx, "SELECT * FROM search_docs WHERE 1=0")
}

func TestMySQLRankedBindsEveryPlaceholder(t *testing.T) {
	ctx, connection, cleanup := openSearchSQLite(t)
	defer cleanup()
	restore := orm.SetDatabase(mysqlRecorder{connection, t})
	defer restore()
	if _, err := MySQLRanked[searchDoc](ctx, "go"); err != nil {
		t.Fatal(err)
	}
}

type searchNullable struct {
	orm.Model
	Title *string `foundry:"CharField,max_length=100,null"`
}

func TestRankScoresPointerText(t *testing.T) {
	orm.Register[searchNullable]()
	weak, strong := "nothing here", "go go go"
	ranked := Rank([]searchNullable{{Title: nil}, {Title: &weak}, {Title: &strong}}, "go", "Title")
	if ranked[0].Title != &strong {
		t.Fatalf("first = %v", ranked[0].Title)
	}
}
