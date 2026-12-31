package orm

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// AggregateOf aggregates over the rows of a relation, like Django's
// annotate(n=Count("books")). relation is a reverse relation name or a
// many-to-many field, and aggregate applies to the related model:
//
//	orm.AggregateOf("books", orm.CountAgg(""))
//	orm.AggregateOf("books", orm.Sum("Pages").Where(orm.Q("Published", true)))
//
// As in Django, COUNT of no rows is 0 and SUM, AVG, MIN and MAX are nil.
func AggregateOf(relation string, aggregate Agg) Expr {
	return relatedAggregate{relation: relation, aggregate: aggregate}
}

type relatedAggregate struct {
	relation  string
	aggregate Agg
}

const relatedAlias, joinAlias = "rel_sub", "rel_j"

func (r relatedAggregate) buildExpr(meta *ModelMeta) (query.Expr, error) {
	if len(meta.PK) != 1 {
		return nil, errs.ImproperlyConfigured("foundry: AggregateOf needs a single-column primary key")
	}
	outer := query.Column{Table: meta.Table, Name: meta.PK[0].Column}

	var (
		target  *ModelMeta
		through *Field
		// near and far are the join table columns pointing at meta and target.
		near, far string
		link      string
	)
	if field := meta.FieldFor(r.relation); field != nil && field.Relation == ManyToMany {
		found, err := metaForType(field.Target)
		if err != nil {
			return nil, err
		}
		target, through, near, far = found, field, field.OwnerColumn, field.TargetColumn
	} else {
		child, field, err := meta.reverseRelation(r.relation)
		if err != nil {
			return nil, err
		}
		if field == nil {
			return nil, errs.ImproperlyConfigured("foundry: %s has no relation %q", meta.GoType.Name(), r.relation)
		}
		target = child
		if field.Relation == ManyToMany {
			through, near, far = field, field.TargetColumn, field.OwnerColumn
		} else {
			link = field.Column
		}
	}

	condition := r.aggregate.Filter
	aggregate := r.aggregate
	aggregate.Filter = nil
	expr, _, err := target.aggregateExpr(aggregate, nil)
	if err != nil {
		return nil, err
	}
	inner := func(string) string { return relatedAlias }
	statement := &query.Select{Columns: []query.SelectColumn{{Expr: qualifyResolve(expr, inner)}}}
	var conditions []query.Expr
	if through == nil {
		statement.From = query.Table{Name: target.Table, Alias: relatedAlias}
		conditions = []query.Expr{query.Cmp{Op: "=", Left: query.Column{Table: relatedAlias, Name: link}, Right: outer}}
	} else {
		if len(target.PK) != 1 {
			return nil, errs.ImproperlyConfigured("foundry: AggregateOf needs a single-column primary key")
		}
		statement.From = query.Table{Name: through.Through, Alias: joinAlias}
		statement.Joins = []query.Join{{
			Type:  query.InnerJoin,
			Table: query.Table{Name: target.Table, Alias: relatedAlias},
			On: query.Cmp{Op: "=",
				Left:  query.Column{Table: joinAlias, Name: far},
				Right: query.Column{Table: relatedAlias, Name: target.PK[0].Column}},
		}}
		conditions = []query.Expr{query.Cmp{Op: "=", Left: query.Column{Table: joinAlias, Name: near}, Right: outer}}
	}
	if condition != nil {
		built, err := condition.build(target)
		if err != nil {
			return nil, err
		}
		if built != nil {
			conditions = append(conditions, qualifyResolve(built, inner))
		}
	}
	statement.Where = andAll(conditions)
	return query.ScalarSubquery{Query: statement}, nil
}

type annotation struct {
	name string
	expr query.Expr
}

// Alias names an expression so that later Filter, Exclude and OrderBy calls can
// use it, and Annotated returns it, like Django's alias() and annotate():
//
//	orm.Objects[Author]().
//		Alias("books", orm.AggregateOf("books", orm.CountAgg(""))).
//		Filter("books__gt", 1).
//		OrderBy("-books").
//		Annotated(ctx)
func (qs *QuerySet[T]) Alias(name string, expression Expr) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if name == "" || name == "?" || name == "pk" || strings.HasPrefix(name, "-") || strings.Contains(name, "__") ||
		next.meta.FieldFor(name) != nil || expression == nil {
		next.err = errs.ImproperlyConfigured("foundry: invalid alias %q", name)
		return next
	}
	built, err := expression.buildExpr(next.meta)
	if err != nil {
		next.err = err
		return next
	}
	next.annotations = appendCopy(next.annotations, annotation{name: name, expr: next.meta.qualify(built)})
	return next
}

func (qs *QuerySet[T]) annotationFor(name string) (query.Expr, bool) {
	for _, item := range qs.annotations {
		if item.name == name {
			return item.expr, true
		}
	}
	return nil, false
}

// annotationCondition builds the condition of a lookup on an alias. found is
// false when the lookup does not name one.
func (qs *QuerySet[T]) annotationCondition(lookup string, value any) (query.Expr, bool, error) {
	name, operator, _ := strings.Cut(lookup, "__")
	left, found := qs.annotationFor(name)
	if !found {
		return nil, false, nil
	}
	condition, err := compareExpr(left, operator, value)
	return condition, true, err
}

// compareExpr applies a comparison operator to an expression.
func compareExpr(left query.Expr, operator string, value any) (query.Expr, error) {
	switch operator {
	case "", "exact", "gt", "gte", "lt", "lte":
		if value == nil && (operator == "" || operator == "exact") {
			return query.IsNull{Expr: left}, nil
		}
		symbol := map[string]string{"": "=", "exact": "=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[operator]
		return query.Cmp{Op: symbol, Left: left, Right: query.Value{V: value}}, nil
	case "in", "range":
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		exprs := make([]query.Expr, len(values))
		for i, item := range values {
			exprs[i] = query.Value{V: item}
		}
		if operator == "in" {
			return query.In{Expr: left, Values: exprs}, nil
		}
		if len(exprs) != 2 {
			return nil, errs.ImproperlyConfigured("foundry: range lookup needs two values, got %d", len(exprs))
		}
		return query.Between{Expr: left, Low: exprs[0], High: exprs[1]}, nil
	case "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		return query.IsNull{Expr: left, Not: !flag}, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: unsupported lookup %q on an expression", operator)
}

// Annotated is a model with the values of the queryset's aliases.
type Annotated[T any] struct {
	Object T
	Values map[string]any
}

// Int returns a numeric value as an integer, whatever type the database
// answers with. A missing or NULL value is 0.
func (a Annotated[T]) Int(name string) int64 { return int64(a.Float(name)) }

// Float is Int for decimal values.
func (a Annotated[T]) Float(name string) float64 {
	switch typed := a.Values[name].(type) {
	case nil:
		return 0
	case []byte:
		number, _ := strconv.ParseFloat(string(typed), 64)
		return number
	default:
		number, _ := strconv.ParseFloat(fmt.Sprint(typed), 64)
		return number
	}
}

// Annotated returns the matching rows together with their alias values.
func (qs *QuerySet[T]) Annotated(ctx context.Context) ([]Annotated[T], error) {
	items, err := qs.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Annotated[T], len(items))
	for i := range items {
		out[i] = Annotated[T]{Object: items[i], Values: map[string]any{}}
	}
	if len(items) == 0 || len(qs.annotations) == 0 {
		return out, nil
	}
	if len(qs.meta.PK) != 1 {
		return nil, errs.ImproperlyConfigured("foundry: Annotated needs a single-column primary key")
	}
	pk := qs.meta.PK[0]
	ids := make([]query.Expr, len(items))
	positions := make(map[string][]int, len(items))
	for i := range items {
		id := fieldAt(reflect.ValueOf(&items[i]).Elem(), pk.Index).Interface()
		ids[i] = query.Value{V: id}
		key := fmt.Sprint(id)
		positions[key] = append(positions[key], i)
	}
	column := query.Column{Table: qs.meta.Table, Name: pk.Column}
	statement := &query.Select{
		Columns: []query.SelectColumn{{Expr: column, Alias: "annotated_pk"}},
		From:    query.Table{Name: qs.meta.Table},
		Where:   query.In{Expr: column, Values: ids},
	}
	for _, item := range qs.annotations {
		statement.Columns = append(statement.Columns, query.SelectColumn{Expr: item.expr, Alias: item.name})
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		values := make([]any, len(statement.Columns))
		destinations := make([]any, len(values))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		key := fmt.Sprint(values[0])
		if raw, ok := values[0].([]byte); ok {
			key = string(raw)
		}
		for _, position := range positions[key] {
			for i, item := range qs.annotations {
				out[position].Values[item.name] = values[i+1]
			}
		}
	}
	return out, rows.Err()
}
