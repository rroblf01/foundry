// Package query is Foundry's relational intermediate representation.
//
// The ORM never concatenates SQL by hand. It builds one of the statements in
// this package, and a Dialect compiles it either to PostgreSQL text or, later,
// to operations executed directly by the SQLite engine.
package query

import (
	"context"

	"github.com/rroblf01/foundry/v3/db"
)

// Statement is a SQL statement in the intermediate representation.
type Statement interface {
	statementNode()
}

// Expr is a scalar SQL expression.
type Expr interface {
	exprNode()
}

// Table references a table, a CTE or a derived subquery.
type Table struct {
	Name  string
	Alias string
	// Query, when non-nil, makes this a derived table: FROM (query) AS alias.
	Query *Select
}

// CTE is a named common table expression.
type CTE struct {
	Name    string
	Columns []string
	Query   *Select
}

// SelectColumn is one projected expression with an optional alias.
type SelectColumn struct {
	Expr  Expr
	Alias string
}

// Order is one ORDER BY term.
type Order struct {
	Expr       Expr
	Desc       bool
	NullsFirst bool
	NullsLast  bool
}

// JoinType selects the join flavour.
type JoinType string

// Supported join types.
const (
	InnerJoin JoinType = "INNER"
	LeftJoin  JoinType = "LEFT"
	RightJoin JoinType = "RIGHT"
)

// Join adds a table to a select.
type Join struct {
	Type  JoinType
	Table Table
	On    Expr
}

// Select reads rows.
type Select struct {
	CTEs            []CTE
	WithRecursive   bool
	Distinct        bool
	Columns         []SelectColumn
	From            Table
	Joins           []Join
	Where           Expr
	GroupBy         []Expr
	GroupingSets    [][]Expr
	Having          Expr
	OrderBy         []Order
	Limit           *int64 // nil means no limit
	Offset          int64
	ForUpdate       bool
	ForUpdateNoWait bool
	ForUpdateSkip   bool
	ForUpdateOf     []string
	// Union, when non-nil, appends or deduplicates another select.
	Union    *Select
	UnionAll bool
	// SetOps chains UNION/INTERSECT/EXCEPT operands.
	SetOps []SetOp
}

// SetOpKind is the SQL set operator.
type SetOpKind string

const (
	SetUnion        SetOpKind = "UNION"
	SetIntersection SetOpKind = "INTERSECT"
	SetDifference   SetOpKind = "EXCEPT"
)

// SetOp is one set operation operand.
type SetOp struct {
	Kind  SetOpKind
	All   bool
	Query *Select
}

// Assignment sets a column in an UPDATE.
type Assignment struct {
	Column string
	Value  Expr
}

// Insert writes rows.
type Insert struct {
	Table     Table
	Columns   []string
	Rows      [][]Expr
	Returning []string
	// Conflict, when non-nil, handles rows that violate a unique constraint.
	Conflict *Conflict
}

// Conflict is an upsert clause. With no Update columns conflicting rows are
// skipped; otherwise they take the inserted values of those columns. Target
// names the unique columns that detect the conflict (ignored by MySQL, which
// considers every unique index).
type Conflict struct {
	Target []string
	Update []string
}

// Update modifies rows.
type Update struct {
	Table     Table
	Sets      []Assignment
	Where     Expr
	Returning []string
}

// Delete removes rows.
type Delete struct {
	Table     Table
	Where     Expr
	Returning []string
}

// Reference is a foreign key definition.
type Reference struct {
	Table    string
	Column   string
	OnDelete string
}

// ColumnDef defines a column in a CREATE TABLE statement.
type ColumnDef struct {
	Name          string
	Type          string
	NotNull       bool
	PrimaryKey    bool
	AutoIncrement bool
	Unique        bool
	Default       Expr
	References    *Reference
	// Generated makes a STORED column computed from this SQL expression.
	Generated string
}

// CreateTable creates a table.
type CreateTable struct {
	Name        string
	IfNotExists bool
	Columns     []ColumnDef
	PrimaryKey  []string
	Uniques     [][]string
}

// DropTable drops a table.
type DropTable struct {
	Name     string
	IfExists bool
}

// CreateIndex creates an index.
type CreateIndex struct {
	Name    string
	Table   string
	Columns []string
	// Expressions are trusted SQL expressions indexed instead of Columns.
	Expressions  []string
	Unique       bool
	IfNotExists  bool
	Concurrently bool
	// Using selects the index method (for example "gin" or "gist").
	Using string
	// OpClasses optionally names the operator class for each column.
	OpClasses []string
	// Descending lists the columns sorted in descending order.
	Descending []string
	// Where is the trusted SQL condition of a partial index.
	Where string
}

// DropIndex drops an index.
type DropIndex struct {
	Name     string
	Table    string
	IfExists bool
}

// AddColumn adds a column to an existing table.
type AddColumn struct {
	Table  string
	Column ColumnDef
}

// RenameColumn renames a column.
type RenameColumn struct {
	Table string
	From  string
	To    string
}

// AlterColumn changes a column's type and nullability.
type AlterColumn struct {
	Table  string
	Column ColumnDef
}

// DropColumn removes a column.
type DropColumn struct {
	Table string
	Name  string
}

func (*Select) statementNode()       {}
func (*Insert) statementNode()       {}
func (*Update) statementNode()       {}
func (*Delete) statementNode()       {}
func (*CreateTable) statementNode()  {}
func (*DropTable) statementNode()    {}
func (*CreateIndex) statementNode()  {}
func (*DropIndex) statementNode()    {}
func (*AddColumn) statementNode()    {}
func (*RenameColumn) statementNode() {}
func (*AlterColumn) statementNode()  {}
func (*DropColumn) statementNode()   {}

// OuterColumn is a correlated reference resolved when a subquery is built.
type OuterColumn struct {
	Name string
}

// Column references a column, optionally qualified with a table or alias.
type Column struct {
	Table string
	Name  string
}

// Value is a literal parameter.
type Value struct {
	V any
}

// Raw is trusted SQL emitted verbatim. It must never contain user input; the
// Random orders rows randomly.
type Random struct{}

func (Random) exprNode() {}

// ORM uses it for constructs such as CURRENT_TIMESTAMP.
type Raw struct {
	SQL string
}

// Star expands to every column of a table, or to "*" when Table is empty.
type Star struct {
	Table string
}

// Func is a function call such as COUNT(*) or COALESCE(a, b).
type Func struct {
	Name     string
	Args     []Expr
	Distinct bool
	Filter   Expr
}

// Bin is a binary arithmetic or concatenation operator.
type Bin struct {
	Op    string
	Left  Expr
	Right Expr
}

// Not negates an expression.
type Not struct {
	Expr Expr
}

// And joins expressions with AND.
type And struct {
	Exprs []Expr
}

// Or joins expressions with OR.
type Or struct {
	Exprs []Expr
}

// Cmp is a comparison such as =, <>, <, LIKE or ILIKE.
type Cmp struct {
	Op    string
	Left  Expr
	Right Expr
}

// IsNull tests for NULL.
type IsNull struct {
	Expr Expr
	Not  bool
}

// In tests membership in a list of expressions.
type In struct {
	Expr   Expr
	Values []Expr
	Not    bool
}

// Between tests a range.
type Between struct {
	Expr Expr
	Low  Expr
	High Expr
	Not  bool
}

// Like matches a string pattern.
type Like struct {
	Expr        Expr
	Pattern     Expr
	Not         bool
	Insensitive bool
	Escape      string
}

// Match evaluates a full-text MATCH predicate. Expr is the table or column
// reference and Query is the search expression (for example an FTS5 query).
type Match struct {
	Expr  Expr
	Query Expr
	Not   bool
}

// Extract reads a date part such as YEAR or MONTH from an expression.
type Extract struct {
	Part string
	Expr Expr
}

// Cast converts an expression to another SQL type.
type Cast struct {
	Expr Expr
	Type string
}

// JSONExtract reads a nested JSON value as text.
type JSONExtract struct {
	Expr Expr
	Path []string
}

// InSubquery tests membership using a subquery.
type InSubquery struct {
	Expr  Expr
	Query *Select
	Not   bool
}

// ExistsSubquery is true when its subquery returns a row.
type ExistsSubquery struct {
	Query *Select
}

// ScalarSubquery projects one value from a subquery.
type ScalarSubquery struct {
	Query *Select
}

// CaseWhen is one WHEN/THEN pair.
type CaseWhen struct {
	When Expr
	Then Expr
}

// Case is a CASE expression.
type Case struct {
	Whens []CaseWhen
	Else  Expr
}

// Window is a window function expression.
type Window struct {
	Expr        Expr
	PartitionBy []Expr
	OrderBy     []Order
	Frame       string
}

// Trunc truncates a date/time expression to a part.
type Trunc struct {
	Part string
	Expr Expr
}

// DateAdd adds or subtracts an interval from a date/time expression.
type DateAdd struct {
	Expr     Expr
	Amount   int
	Unit     string
	Subtract bool
}

func (OuterColumn) exprNode()    {}
func (Column) exprNode()         {}
func (Value) exprNode()          {}
func (Raw) exprNode()            {}
func (Star) exprNode()           {}
func (Func) exprNode()           {}
func (Bin) exprNode()            {}
func (Not) exprNode()            {}
func (And) exprNode()            {}
func (Or) exprNode()             {}
func (Cmp) exprNode()            {}
func (IsNull) exprNode()         {}
func (In) exprNode()             {}
func (Between) exprNode()        {}
func (Like) exprNode()           {}
func (Match) exprNode()          {}
func (Extract) exprNode()        {}
func (Cast) exprNode()           {}
func (JSONExtract) exprNode()    {}
func (InSubquery) exprNode()     {}
func (ScalarSubquery) exprNode() {}
func (ExistsSubquery) exprNode() {}
func (Case) exprNode()           {}
func (Window) exprNode()         {}
func (Trunc) exprNode()          {}
func (DateAdd) exprNode()        {}

// Executor is implemented by backends that run the IR directly instead of
// compiling it to SQL text. The SQLite engine uses this so that subqueries,
// joins and aggregates never need a SQL parser.
type Executor interface {
	ExecSelect(ctx context.Context, stmt *Select) (db.Rows, error)
}
