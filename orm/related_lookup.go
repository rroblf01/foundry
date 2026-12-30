package orm

import (
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

func isTransform(name string) bool {
	switch name {
	case "year", "month", "day", "hour", "minute", "second", "week", "quarter",
		"iso_year", "iso_week", "day_of_year", "week_day", "date", "time":
		return true
	}
	return false
}

// transformCondition handles date parts and casts, optionally followed by a
// comparison, as in "created__year__gte" or "created__date".
func (m *ModelMeta) transformCondition(field *Field, transform string, rest []string, value any) (query.Expr, error) {
	if len(rest) > 1 {
		return nil, errs.ImproperlyConfigured("foundry: unsupported lookup after %q", transform)
	}
	column := query.Column{Name: field.Column}
	var left query.Expr
	switch transform {
	case "date", "time":
		left = query.Cast{Expr: column, Type: transform}
	case "week_day":
		// Django counts Sunday as 1 while SQL's DOW counts it as 0.
		left = query.Bin{Op: "+", Left: query.Extract{Part: "DOW", Expr: column}, Right: query.Value{V: 1}}
	case "iso_year":
		left = query.Extract{Part: "ISOYEAR", Expr: column}
	case "iso_week":
		left = query.Extract{Part: "WEEK", Expr: column}
	case "day_of_year":
		left = query.Extract{Part: "DOY", Expr: column}
	default:
		left = query.Extract{Part: strings.ToUpper(transform), Expr: column}
	}
	right := func(item any) (query.Expr, error) {
		if stamp, ok := item.(time.Time); ok {
			switch transform {
			case "date":
				return query.Value{V: stamp.Format("2006-01-02")}, nil
			case "time":
				return query.Value{V: stamp.Format("15:04:05.999999999")}, nil
			}
		}
		if _, ok := item.(string); ok && (transform == "date" || transform == "time") {
			return query.Value{V: item}, nil
		}
		return m.lookupValue(field, item)
	}
	operator := "exact"
	if len(rest) == 1 {
		operator = rest[0]
	}
	switch operator {
	case "exact", "gt", "gte", "lt", "lte":
		expr, err := right(value)
		if err != nil {
			return nil, err
		}
		symbol := map[string]string{"exact": "=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[operator]
		return query.Cmp{Op: symbol, Left: left, Right: expr}, nil
	case "in", "range":
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		exprs := make([]query.Expr, len(values))
		for i, item := range values {
			if exprs[i], err = right(item); err != nil {
				return nil, err
			}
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
		return query.IsNull{Expr: column, Not: !flag}, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: unsupported lookup %q after %q", operator, transform)
}

// reverseRelation finds the field of another model that points at m under name:
// its related_name or, without one, the lowercased model name.
func (m *ModelMeta) reverseRelation(name string) (*ModelMeta, *Field, error) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	var model *ModelMeta
	var found *Field
	for _, candidate := range registry {
		for _, field := range append(candidate.Fields[:len(candidate.Fields):len(candidate.Fields)], candidate.M2M...) {
			if field.Inherited || field.Target != m.GoType {
				continue
			}
			if field.Relation != ForeignKey && field.Relation != OneToOne && field.Relation != ManyToMany {
				continue
			}
			related := field.RelatedName
			if related == "" {
				related = strings.ToLower(candidate.GoType.Name())
			}
			if related != name {
				continue
			}
			if found != nil {
				return nil, nil, errs.ImproperlyConfigured(
					"foundry: %s: reverse relation %q is ambiguous; set related_name", m.GoType.Name(), name)
			}
			model, found = candidate, field
		}
	}
	return model, found, nil
}

// reverseCondition filters m by the rows that relate to it, as in
// Filter("posts__title", "Go") on an author. found is false when no relation
// is called name.
func (m *ModelMeta) reverseCondition(name string, rest []string, value any) (query.Expr, bool, error) {
	child, field, err := m.reverseRelation(name)
	if err != nil || field == nil {
		return nil, false, err
	}
	if len(m.PK) != 1 || len(child.PK) != 1 {
		return nil, true, errs.ImproperlyConfigured("foundry: reverse lookup %q needs single-column primary keys", name)
	}
	pk := query.Column{Name: m.PK[0].Column}
	statement := &query.Select{From: query.Table{Name: child.Table}}
	link := query.Column{Table: child.Table, Name: field.Column}
	if field.Relation == ManyToMany {
		link = query.Column{Table: "rj", Name: field.TargetColumn}
		statement.From = query.Table{Name: field.Through, Alias: "rj"}
		statement.Joins = []query.Join{{
			Type:  query.InnerJoin,
			Table: query.Table{Name: child.Table},
			On: query.Cmp{Op: "=",
				Left:  query.Column{Table: "rj", Name: field.OwnerColumn},
				Right: query.Column{Table: child.Table, Name: child.PK[0].Column}},
		}}
	}
	statement.Columns = []query.SelectColumn{{Expr: link}}
	conditions := []query.Expr{query.IsNull{Expr: link, Not: true}}
	negated := false
	// As in Django, filter(books=None) means "has no books".
	if value == nil && (len(rest) == 0 || len(rest) == 1 && rest[0] == "exact") {
		rest, value = []string{"isnull"}, true
	}
	switch {
	case len(rest) == 1 && rest[0] == "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, true, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		negated = flag
	default:
		lookup := strings.Join(rest, "__")
		if len(rest) == 0 || isLookupOperator(rest[0]) {
			lookup = strings.TrimSuffix("pk__"+lookup, "__")
			if id, err := relationID(value); err == nil && len(rest) == 0 {
				value = id
			}
		}
		inner, err := child.buildCondition(lookup, value)
		if err != nil {
			return nil, true, err
		}
		conditions = append(conditions, qualify(inner, child.Table))
	}
	statement.Where = andAll(conditions)
	matching := query.InSubquery{Expr: pk, Query: statement, Not: negated}
	// Django's outer join also matches the rows without any related object
	// when asked for a NULL field of the relation.
	if flag, ok := value.(bool); ok && flag && len(rest) > 1 && rest[len(rest)-1] == "isnull" {
		all := *statement
		all.Where = conditions[0]
		return query.Or{Exprs: []query.Expr{matching, query.InSubquery{Expr: pk, Query: &all, Not: true}}}, true, nil
	}
	return matching, true, nil
}

// hasSubquery reports whether a condition embeds a SELECT.
func hasSubquery(expr query.Expr) bool {
	anyOf := func(exprs ...query.Expr) bool {
		for _, item := range exprs {
			if hasSubquery(item) {
				return true
			}
		}
		return false
	}
	switch e := expr.(type) {
	case query.InSubquery, query.ScalarSubquery:
		return true
	case query.And:
		return anyOf(e.Exprs...)
	case query.Or:
		return anyOf(e.Exprs...)
	case query.Not:
		return anyOf(e.Expr)
	case query.Cmp:
		return anyOf(e.Left, e.Right)
	case query.Bin:
		return anyOf(e.Left, e.Right)
	case query.IsNull:
		return anyOf(e.Expr)
	case query.In:
		return anyOf(e.Expr) || anyOf(e.Values...)
	case query.Between:
		return anyOf(e.Expr, e.Low, e.High)
	case query.Like:
		return anyOf(e.Expr, e.Pattern)
	case query.Func:
		return anyOf(e.Args...) || anyOf(e.Filter)
	case query.Cast:
		return anyOf(e.Expr)
	case query.Extract:
		return anyOf(e.Expr)
	case query.Case:
		for _, when := range e.Whens {
			if anyOf(when.When, when.Then) {
				return true
			}
		}
		return anyOf(e.Else)
	}
	return false
}

// subquery is implemented by querysets usable as the value of an "__in" lookup.
type subquery interface {
	subqueryStatement() (*query.Select, error)
}

func subqueryIn(column query.Expr, value any) (query.Expr, bool, error) {
	source, ok := value.(subquery)
	if !ok {
		return nil, false, nil
	}
	statement, err := source.subqueryStatement()
	if err != nil {
		return nil, true, err
	}
	return query.InSubquery{Expr: column, Query: statement}, true, nil
}

// subqueryStatement selects the primary key, so that
// Filter("author__in", authors) works as in Django.
func (qs *QuerySet[T]) subqueryStatement() (*query.Select, error) {
	return qs.columnStatement("pk")
}

func (qs *QuerySet[T]) columnStatement(name string) (*query.Select, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	var field *Field
	if name == "pk" && len(qs.meta.PK) == 1 {
		field = qs.meta.PK[0]
	} else {
		var err error
		if field, err = qs.meta.localField(name); err != nil {
			return nil, err
		}
	}
	statement := qs.selectStatement([]*Field{field})
	statement.ForUpdate = false
	if !qs.sliced() {
		statement.OrderBy = nil
	}
	return statement, nil
}

type columnSubquery[T any] struct {
	qs   *QuerySet[T]
	name string
}

func (s columnSubquery[T]) subqueryStatement() (*query.Select, error) {
	return s.qs.columnStatement(s.name)
}

// ValuesQuery selects one field as the value of an "__in" lookup, like
// Django's values("field") subqueries:
//
//	authors.Filter("pk__in", posts.ValuesQuery("Author"))
func (qs *QuerySet[T]) ValuesQuery(field string) any {
	return columnSubquery[T]{qs: qs, name: field}
}

// Exists is a condition that holds when the queryset returns a row, usually
// correlated with OuterRef. Negate it with Not for ~Exists:
//
//	authors.FilterQ(orm.Exists(posts.Filter("Author", orm.OuterRef{Column: "id"})))
func Exists[T any](qs *QuerySet[T]) *QExpr {
	return &QExpr{connector: "AND", custom: func(outer *ModelMeta) (query.Expr, error) {
		if qs == nil {
			return nil, errs.ImproperlyConfigured("foundry: Exists needs a queryset")
		}
		if qs.err != nil {
			return nil, qs.err
		}
		statement := qs.selectStatement(nil)
		statement.Columns = []query.SelectColumn{{Expr: query.Value{V: 1}}}
		statement.OrderBy = nil
		statement.ForUpdate = false
		one := int64(1)
		statement.Limit = &one
		aliasSelfReference(statement, outer.Table)
		statement.Where = bindOuter(statement.Where, outer.Table)
		return query.IsNull{Expr: query.ScalarSubquery{Query: statement}, Not: true}, nil
	}}
}
