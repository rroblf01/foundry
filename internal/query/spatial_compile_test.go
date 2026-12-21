package query

import (
	"strings"
	"testing"
)

type mysqlDialect struct{}

func (mysqlDialect) Name() string                  { return "mysql" }
func (mysqlDialect) Placeholder(int) string        { return "?" }
func (mysqlDialect) QuoteIdent(name string) string { return "`" + name + "`" }
func (mysqlDialect) SupportsReturning() bool       { return false }
func (mysqlDialect) LikeOperator(bool) string      { return "LIKE" }

func TestMySQLSpatialFunctionCompilation(t *testing.T) {
	stmt := &Select{
		Columns: []SelectColumn{{Expr: Column{Name: "id"}}},
		From:    Table{Name: "places"},
		Where: Func{Name: "ST_DWithin", Args: []Expr{
			Column{Name: "location"},
			Value{V: "POINT(1 1)"},
			Value{V: 0.5},
		}},
	}
	sql, args, err := Compile(mysqlDialect{}, stmt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "(ST_Distance(`location`, ?) <= ?)") || len(args) != 2 {
		t.Fatalf("mysql spatial sql = %q args=%v", sql, args)
	}
	covers := &Select{Columns: []SelectColumn{{Expr: Value{V: 1}}}, Where: Func{Name: "ST_Covers", Args: []Expr{Column{Name: "a"}, Column{Name: "b"}}}}
	sql, _, err = Compile(mysqlDialect{}, covers)
	if err != nil || !strings.Contains(sql, "ST_Contains(`a`, `b`)") {
		t.Fatalf("mysql covers sql = %q err=%v", sql, err)
	}
	covered := &Select{Columns: []SelectColumn{{Expr: Value{V: 1}}}, Where: Func{Name: "ST_CoveredBy", Args: []Expr{Column{Name: "a"}, Column{Name: "b"}}}}
	sql, _, err = Compile(mysqlDialect{}, covered)
	if err != nil || !strings.Contains(sql, "ST_Within(`a`, `b`)") {
		t.Fatalf("mysql coveredby sql = %q err=%v", sql, err)
	}
}
