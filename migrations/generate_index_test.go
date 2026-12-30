package migrations

import (
	"go/parser"
	"testing"
)

// Optional index settings must stay inside the composite literal.
func TestIndexLiteralsAreValidGo(t *testing.T) {
	index := IndexDef{Name: "i", Fields: []string{"a"}, Using: "gin", OpClasses: []string{"x"}, Concurrently: true, Condition: "a > 0", Descending: []string{"a"}}
	create := CreateIndex{Table: "t", Name: "i", Fields: []string{"a"}, Using: "gin", Concurrently: true, Condition: "a > 0"}
	created, err := operationLiteral(create)
	if err != nil {
		t.Fatal(err)
	}
	for _, literal := range []string{created, indexDefLiteral(index), indexDefsLiteral([]IndexDef{index, index})} {
		if _, err := parser.ParseExpr(literal); err != nil {
			t.Fatalf("%s: %v", literal, err)
		}
	}
}
