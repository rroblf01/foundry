package orm

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Expr is a scalar SQL expression usable in filters and annotations.
type Expr interface {
	buildExpr(meta *ModelMeta) (query.Expr, error)
}

// OuterRef references a column from the outer query inside a Subquery. The
// name is a database column name, not a Go field name.
type OuterRef struct{ Column string }

func (o OuterRef) buildExpr(*ModelMeta) (query.Expr, error) {
	if o.Column == "" {
		return nil, errs.ImproperlyConfigured("foundry: OuterRef needs a column")
	}
	return query.OuterColumn{Name: o.Column}, nil
}

// Subquery projects one field from another queryset. It is a scalar subquery
// and must return at most one row.
type Subquery[T any] struct {
	Query *QuerySet[T]
	Field string
}

func (s Subquery[T]) buildExpr(outer *ModelMeta) (query.Expr, error) {
	if s.Query == nil || s.Query.meta == nil {
		return nil, errs.ImproperlyConfigured("foundry: Subquery needs a queryset")
	}
	if s.Query.err != nil {
		return nil, s.Query.err
	}
	fieldName := s.Field
	if fieldName == "" {
		if len(s.Query.meta.PK) != 1 {
			return nil, errs.ImproperlyConfigured("foundry: Subquery needs an explicit field for a composite key")
		}
		fieldName = s.Query.meta.PK[0].GoName
	}
	field := s.Query.meta.FieldFor(fieldName)
	if field == nil {
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", s.Query.meta.GoType.Name(), fieldName)
	}
	statement := s.Query.selectStatement([]*Field{field})
	if statement.Limit == nil {
		limit := int64(1)
		statement.Limit = &limit
	}
	statement.Distinct = false
	aliasSelfReference(statement, outer.Table)
	statement.Where = bindOuter(statement.Where, outer.Table)
	return query.ScalarSubquery{Query: statement}, nil
}

// WhenClause is one CASE WHEN condition.
type WhenClause struct {
	Condition *QExpr
	Then      any
}

// When builds a CASE WHEN condition.
func When(condition *QExpr, then any) WhenClause {
	return WhenClause{Condition: condition, Then: then}
}

// CaseExpr is a CASE expression.
type CaseExpr struct {
	Whens []WhenClause
	Else  any
}

// Case builds a CASE expression.
func Case(whens ...WhenClause) CaseExpr {
	return CaseExpr{Whens: whens}
}

// Otherwise sets the ELSE value.
func (c CaseExpr) Otherwise(value any) CaseExpr {
	c.Else = value
	return c
}

func (c CaseExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if len(c.Whens) == 0 {
		return nil, errs.ImproperlyConfigured("foundry: Case needs at least one When")
	}
	result := query.Case{}
	for _, when := range c.Whens {
		if when.Condition == nil {
			return nil, errs.ImproperlyConfigured("foundry: When needs a condition")
		}
		condition, err := when.Condition.build(meta)
		if err != nil {
			return nil, err
		}
		then, err := expressionValue(meta, when.Then)
		if err != nil {
			return nil, err
		}
		result.Whens = append(result.Whens, query.CaseWhen{When: condition, Then: then})
	}
	if c.Else != nil {
		value, err := expressionValue(meta, c.Else)
		if err != nil {
			return nil, err
		}
		result.Else = value
	}
	return result, nil
}

// CastExpr converts a value to a SQL type.
type CastExpr struct {
	Value any
	Type  string
}

// Cast builds a CAST expression.
func Cast(value any, sqlType string) CastExpr { return CastExpr{Value: value, Type: sqlType} }

func (c CastExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if c.Type == "" {
		return nil, errs.ImproperlyConfigured("foundry: Cast needs a SQL type")
	}
	value, err := expressionValue(meta, c.Value)
	if err != nil {
		return nil, err
	}
	return query.Cast{Expr: value, Type: c.Type}, nil
}

// CoalesceExpr returns the first non-NULL value.
type CoalesceExpr struct{ Values []any }

// Coalesce builds COALESCE(values...).
func Coalesce(values ...any) CoalesceExpr { return CoalesceExpr{Values: values} }

func (c CoalesceExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if len(c.Values) == 0 {
		return nil, errs.ImproperlyConfigured("foundry: Coalesce needs at least one value")
	}
	args := make([]query.Expr, 0, len(c.Values))
	for _, value := range c.Values {
		expr, err := expressionValue(meta, value)
		if err != nil {
			return nil, err
		}
		args = append(args, expr)
	}
	return query.Func{Name: "COALESCE", Args: args}, nil
}

// FuncExpr is a general SQL function call.
type FuncExpr struct {
	Name string
	Args []any
}

// Func builds a function call.
func Func(name string, args ...any) FuncExpr { return FuncExpr{Name: name, Args: args} }

// PercentileCont builds PERCENTILE_CONT(fraction) over field.
func PercentileCont(fraction float64, field string) FuncExpr {
	return Func("PERCENTILE_CONT", Cast(fraction, "DOUBLE PRECISION"), F(field))
}

// PercentileDisc builds PERCENTILE_DISC(fraction) over field.
func PercentileDisc(fraction float64, field string) FuncExpr {
	return Func("PERCENTILE_DISC", Cast(fraction, "DOUBLE PRECISION"), F(field))
}

func (f FuncExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if f.Name == "" {
		return nil, errs.ImproperlyConfigured("foundry: Func needs a name")
	}
	args := make([]query.Expr, 0, len(f.Args))
	for _, value := range f.Args {
		expr, err := expressionValue(meta, value)
		if err != nil {
			return nil, err
		}
		args = append(args, expr)
	}
	return query.Func{Name: f.Name, Args: args}, nil
}

// WindowExpr is a window function such as ROW_NUMBER or SUM.
type WindowExpr struct {
	Function  string
	Args      []any
	Partition []string
	Order     []string
	Frame     string
	Filter    *QExpr
}

// WindowFunc builds a window function call.
func WindowFunc(name string, args ...any) WindowExpr {
	return WindowExpr{Function: name, Args: args}
}

// PartitionBy sets the window partition fields.
func (w WindowExpr) PartitionBy(fields ...string) WindowExpr {
	w.Partition = append([]string(nil), fields...)
	return w
}

// OrderByWindow sets the window ordering fields (prefix with - for DESC).
func (w WindowExpr) OrderByWindow(fields ...string) WindowExpr {
	w.Order = append([]string(nil), fields...)
	return w
}

// WithFrame sets an explicit SQL frame clause.
func (w WindowExpr) WithFrame(frame string) WindowExpr {
	w.Frame = frame
	return w
}

// Where attaches an aggregate FILTER (WHERE ...) condition.
func (w WindowExpr) Where(condition *QExpr) WindowExpr {
	w.Filter = condition
	return w
}

// RowNumber builds ROW_NUMBER().
func RowNumber() WindowExpr { return WindowFunc("ROW_NUMBER") }

// Rank builds RANK().
func Rank() WindowExpr { return WindowFunc("RANK") }

// DenseRank builds DENSE_RANK().
func DenseRank() WindowExpr { return WindowFunc("DENSE_RANK") }

// Lag builds LAG(value, offset).
func Lag(value any, offset int) WindowExpr { return WindowFunc("LAG", value, offset) }

// Lead builds LEAD(value, offset).
func Lead(value any, offset int) WindowExpr { return WindowFunc("LEAD", value, offset) }

// NTile builds NTILE(buckets).
func NTile(buckets int) WindowExpr { return WindowFunc("NTILE", buckets) }

// FirstValue builds FIRST_VALUE(value).
func FirstValue(value any) WindowExpr { return WindowFunc("FIRST_VALUE", value) }

// LastValue builds LAST_VALUE(value).
func LastValue(value any) WindowExpr { return WindowFunc("LAST_VALUE", value) }

// NthValue builds NTH_VALUE(value, n).
func NthValue(value any, n int) WindowExpr { return WindowFunc("NTH_VALUE", value, n) }

// CumeDist builds CUME_DIST().
func CumeDist() WindowExpr { return WindowFunc("CUME_DIST") }

// PercentRank builds PERCENT_RANK().
func PercentRank() WindowExpr { return WindowFunc("PERCENT_RANK") }

// Mode builds MODE() WITHIN GROUP (ORDER BY field).
func Mode(field string) FuncExpr { return Func("MODE", F(field)) }

func (w WindowExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if w.Function == "" {
		return nil, errs.ImproperlyConfigured("foundry: WindowFunc needs a name")
	}
	args := make([]query.Expr, 0, len(w.Args))
	for _, value := range w.Args {
		expr, err := expressionValue(meta, value)
		if err != nil {
			return nil, err
		}
		args = append(args, expr)
	}
	var filter query.Expr
	if w.Filter != nil {
		built, err := w.Filter.build(meta)
		if err != nil {
			return nil, err
		}
		filter = built
	}
	result := query.Window{Expr: query.Func{Name: w.Function, Args: args, Filter: filter}, Frame: w.Frame}
	for _, name := range w.Partition {
		column, err := meta.Column(name)
		if err != nil {
			return nil, err
		}
		result.PartitionBy = append(result.PartitionBy, column)
	}
	for _, name := range w.Order {
		desc, nullsFirst, nullsLast, fieldName := parseOrderTerm(name)
		column, err := meta.Column(fieldName)
		if err != nil {
			return nil, err
		}
		result.OrderBy = append(result.OrderBy, query.Order{
			Expr: column, Desc: desc, NullsFirst: nullsFirst, NullsLast: nullsLast,
		})
	}
	return result, nil
}

// ExtractExpr reads a date/time part from a field.
type ExtractExpr struct {
	Field string
	Part  string
}

// Extract reads part (year, month, epoch, ...) from field.
func Extract(field, part string) ExtractExpr { return ExtractExpr{Field: field, Part: part} }

func (e ExtractExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if e.Field == "" || e.Part == "" {
		return nil, errs.ImproperlyConfigured("foundry: Extract needs a field and part")
	}
	column, err := meta.Column(e.Field)
	if err != nil {
		return nil, err
	}
	return query.Extract{Part: strings.ToUpper(e.Part), Expr: column}, nil
}

// DateAddExpr adds or subtracts an interval from a date/time field.
type DateAddExpr struct {
	Field    string
	Amount   int
	Unit     string
	Subtract bool
}

// DateAdd adds amount units to field.
func DateAdd(field string, amount int, unit string) DateAddExpr {
	return DateAddExpr{Field: field, Amount: amount, Unit: unit}
}

// DateSub subtracts amount units from field.
func DateSub(field string, amount int, unit string) DateAddExpr {
	return DateAddExpr{Field: field, Amount: amount, Unit: unit, Subtract: true}
}

func (d DateAddExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if d.Field == "" || d.Unit == "" {
		return nil, errs.ImproperlyConfigured("foundry: DateAdd needs a field and unit")
	}
	column, err := meta.Column(d.Field)
	if err != nil {
		return nil, err
	}
	return query.DateAdd{Expr: column, Amount: d.Amount, Unit: d.Unit, Subtract: d.Subtract}, nil
}

// TruncExpr truncates a date/time field.
type TruncExpr struct {
	Field string
	Kind  string
}

// Trunc builds a date truncation expression.
func Trunc(field, kind string) TruncExpr { return TruncExpr{Field: field, Kind: kind} }

// TruncYear truncates a field to its year.
func TruncYear(field string) TruncExpr { return Trunc(field, "year") }

// TruncMonth truncates a field to its month.
func TruncMonth(field string) TruncExpr { return Trunc(field, "month") }

// TruncDay truncates a field to its day.
func TruncDay(field string) TruncExpr { return Trunc(field, "day") }

func (t TruncExpr) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if t.Field == "" || t.Kind == "" {
		return nil, errs.ImproperlyConfigured("foundry: Trunc needs a field and kind")
	}
	column, err := meta.Column(t.Field)
	if err != nil {
		return nil, err
	}
	return query.Trunc{Part: t.Kind, Expr: column}, nil
}

// NamedExpr is an expression with a result alias.
type NamedExpr struct {
	Expression Expr
	Alias      string
}

// As names an expression.
func As(expression Expr, alias string) NamedExpr {
	return NamedExpr{Expression: expression, Alias: alias}
}

// AnnotateExpressions projects scalar expressions, optionally grouped by the
// fields selected with GroupBy.
func (qs *QuerySet[T]) AnnotateExpressions(ctx context.Context, expressions ...NamedExpr) ([]map[string]any, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	if len(expressions) == 0 {
		return nil, errs.ImproperlyConfigured("foundry: AnnotateExpressions needs at least one expression")
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}
	groupFields := qs.allGroupFields()
	columns := make([]query.SelectColumn, 0, len(groupFields)+len(expressions))
	keys := make([]string, 0, len(groupFields)+len(expressions))
	for _, field := range groupFields {
		columns = append(columns, query.SelectColumn{
			Expr: query.Column{Table: qs.meta.Table, Name: field.Column}, Alias: field.Column,
		})
		keys = append(keys, field.Column)
	}
	for _, expression := range expressions {
		if expression.Expression == nil || expression.Alias == "" {
			return nil, errs.ImproperlyConfigured("foundry: annotated expression needs a value and alias")
		}
		built, err := expression.Expression.buildExpr(qs.meta)
		if err != nil {
			return nil, err
		}
		columns = append(columns, query.SelectColumn{Expr: qualify(built, qs.meta.Table), Alias: expression.Alias})
		keys = append(keys, expression.Alias)
	}
	statement := qs.selectStatement(nil)
	statement.Columns = columns
	if len(qs.groupingSets) > 0 {
		statement.GroupingSets = make([][]query.Expr, 0, len(qs.groupingSets))
		for _, set := range qs.groupingSets {
			exprs := make([]query.Expr, 0, len(set))
			for _, field := range set {
				exprs = append(exprs, query.Column{Table: qs.meta.Table, Name: field.Column})
			}
			statement.GroupingSets = append(statement.GroupingSets, exprs)
		}
	} else {
		groupExprs := make([]query.Expr, 0, len(qs.groupBy))
		for _, field := range qs.groupBy {
			groupExprs = append(groupExprs, query.Column{Table: qs.meta.Table, Name: field.Column})
		}
		statement.GroupBy = groupExprs
	}
	statement.OrderBy = nil
	if len(groupFields) == 0 {
		statement.Limit = nil
		statement.Offset = 0
	} else {
		statement.Limit = qs.limit
		statement.Offset = qs.offset
	}
	statement.Distinct = false
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		values := make([]any, len(keys))
		destinations := make([]any, len(keys))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		record := make(map[string]any, len(keys))
		for i, key := range keys {
			record[key] = values[i]
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		return []map[string]any{}, nil
	}
	return out, nil
}

func bindOuter(expr query.Expr, table string) query.Expr {
	switch e := expr.(type) {
	case query.OuterColumn:
		return query.Column{Table: table, Name: e.Name}
	case query.And:
		return query.And{Exprs: bindOuterAll(e.Exprs, table)}
	case query.Or:
		return query.Or{Exprs: bindOuterAll(e.Exprs, table)}
	case query.Not:
		return query.Not{Expr: bindOuter(e.Expr, table)}
	case query.Cmp:
		return query.Cmp{Op: e.Op, Left: bindOuter(e.Left, table), Right: bindOuter(e.Right, table)}
	case query.Bin:
		return query.Bin{Op: e.Op, Left: bindOuter(e.Left, table), Right: bindOuter(e.Right, table)}
	case query.IsNull:
		return query.IsNull{Expr: bindOuter(e.Expr, table), Not: e.Not}
	case query.In:
		return query.In{Expr: bindOuter(e.Expr, table), Values: bindOuterAll(e.Values, table), Not: e.Not}
	case query.Between:
		return query.Between{Expr: bindOuter(e.Expr, table), Low: bindOuter(e.Low, table), High: bindOuter(e.High, table), Not: e.Not}
	case query.Like:
		return query.Like{Expr: bindOuter(e.Expr, table), Pattern: bindOuter(e.Pattern, table), Not: e.Not, Insensitive: e.Insensitive, Escape: e.Escape}
	case query.Extract:
		return query.Extract{Part: e.Part, Expr: bindOuter(e.Expr, table)}
	case query.Cast:
		return query.Cast{Expr: bindOuter(e.Expr, table), Type: e.Type}
	case query.Func:
		return query.Func{Name: e.Name, Args: bindOuterAll(e.Args, table), Distinct: e.Distinct, Filter: bindOuter(e.Filter, table)}
	case query.Case:
		result := query.Case{Else: bindOuter(e.Else, table)}
		for _, when := range e.Whens {
			result.Whens = append(result.Whens, query.CaseWhen{When: bindOuter(when.When, table), Then: bindOuter(when.Then, table)})
		}
		return result
	default:
		return expr
	}
}

func bindOuterAll(exprs []query.Expr, table string) []query.Expr {
	out := make([]query.Expr, len(exprs))
	for i, expr := range exprs {
		out[i] = bindOuter(expr, table)
	}
	return out
}

func expressionValue(meta *ModelMeta, value any) (query.Expr, error) {
	if expression, ok := value.(Expr); ok {
		return expression.buildExpr(meta)
	}
	return valueExpr(meta, value)
}
