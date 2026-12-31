package orm

import "testing"

type exprIndexUnnamed struct {
	Model
	Name string `foundry:"CharField"`
}

func (exprIndexUnnamed) Meta() Meta {
	return Meta{Indexes: []Index{{Expressions: []string{"LOWER(name)"}}}}
}

type exprConstraintMixed struct {
	Model
	Name string `foundry:"CharField"`
}

func (exprConstraintMixed) Meta() Meta {
	return Meta{Constraints: []Constraint{{Name: "mixed", Fields: []string{"Name"}, Expressions: []string{"LOWER(name)"}}}}
}

func TestExpressionIndexDeclarationErrors(t *testing.T) {
	if err := TryRegister[exprIndexUnnamed](); err == nil {
		t.Error("an expression index without a name was accepted")
	}
	if err := TryRegister[exprConstraintMixed](); err == nil {
		t.Error("a constraint with Fields and Expressions was accepted")
	}
}
