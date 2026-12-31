package orm

import (
	"context"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// groupColumn is one column of a GROUP BY clause and its key in the records
// Annotate returns.
type groupColumn struct {
	key    string
	column query.Column
}

// groupTerm is an ordering term of a grouped query, resolved by Annotate: it
// may name an aggregate that does not exist yet.
type groupTerm struct {
	name                        string
	expr                        query.Expr
	desc, nullsFirst, nullsLast bool
}

type havingTerm struct {
	lookup string
	value  any
}

// GroupBy groups the rows by the given fields for Annotate. A name may follow
// relations, such as "author__name", and its records use that name as key;
// the model's own fields are keyed by column name.
func (qs *QuerySet[T]) GroupBy(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	joins := pathJoins{prefix: "gb"}
	columns, err := next.meta.groupColumns(names, &joins)
	if err != nil {
		next.err = err
		return next
	}
	if len(names) == 0 {
		columns, err = next.meta.groupColumns(fieldNames(next.meta.Fields), &joins)
		if err != nil {
			next.err = err
			return next
		}
	}
	next.groupBy = columns
	next.groupJoins = joins
	next.groupingSets = nil
	return next
}

// Having keeps the groups matching lookup/value pairs, combined with AND. A
// lookup names an aggregate passed to Annotate or a grouped field, with one of
// the exact, gt, gte, lt, lte, in, range and isnull operators:
//
//	Objects[Post]().GroupBy("Author").Having("posts__gt", 5).
//		Annotate(ctx, CountAgg("ID").As("posts"))
func (qs *QuerySet[T]) Having(pairs ...any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if len(pairs)%2 != 0 {
		next.err = errs.ImproperlyConfigured("foundry: having arguments must be lookup/value pairs")
		return next
	}
	for i := 0; i < len(pairs); i += 2 {
		lookup, ok := pairs[i].(string)
		if !ok {
			next.err = errs.ImproperlyConfigured("foundry: having lookup %d must be a string, got %T", i/2, pairs[i])
			return next
		}
		next.having = appendCopy(next.having, havingTerm{lookup: lookup, value: pairs[i+1]})
	}
	return next
}

func (qs *QuerySet[T]) grouped() bool { return len(qs.groupBy) > 0 || len(qs.groupingSets) > 0 }

func fieldNames(fields []*Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.GoName
	}
	return names
}

func (m *ModelMeta) groupColumns(names []string, joins *pathJoins) ([]groupColumn, error) {
	out := make([]groupColumn, 0, len(names))
	for _, name := range names {
		if field, err := m.localField(name); err == nil {
			if field.Relation == ManyToMany {
				return nil, errs.ImproperlyConfigured("foundry: cannot group by the many-to-many field %q", field.GoName)
			}
			table := field.Table
			if table == "" {
				table = m.Table
			}
			out = append(out, groupColumn{key: field.Column, column: query.Column{Table: table, Name: field.Column}})
			continue
		}
		column, _, err := m.resolvePath(name, joins)
		if err != nil {
			return nil, err
		}
		out = append(out, groupColumn{key: name, column: column})
	}
	return out, nil
}

// GroupByRollup groups by every prefix of names, from the full list down to
// the empty set.
func (qs *QuerySet[T]) GroupByRollup(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	joins := pathJoins{prefix: "gb"}
	columns, err := next.meta.groupColumns(names, &joins)
	if err != nil {
		next.err = err
		return next
	}
	sets := make([][]groupColumn, 0, len(columns)+1)
	for length := len(columns); length >= 0; length-- {
		sets = append(sets, append([]groupColumn(nil), columns[:length]...))
	}
	next.groupBy = nil
	next.groupJoins = joins
	next.groupingSets = sets
	return next
}

// GroupByCube groups by every subset of names.
func (qs *QuerySet[T]) GroupByCube(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	joins := pathJoins{prefix: "gb"}
	fields, err := next.meta.groupColumns(names, &joins)
	if err != nil {
		next.err = err
		return next
	}
	if len(fields) > 12 {
		next.err = errs.ImproperlyConfigured("foundry: GroupByCube supports at most 12 fields")
		return next
	}
	sets := make([][]groupColumn, 0, 1<<len(fields))
	for mask := 0; mask < 1<<len(fields); mask++ {
		set := make([]groupColumn, 0, len(fields))
		for index, field := range fields {
			if mask&(1<<index) != 0 {
				set = append(set, field)
			}
		}
		sets = append(sets, set)
	}
	next.groupBy = nil
	next.groupJoins = joins
	next.groupingSets = sets
	return next
}

// GroupByGroupingSets groups by the explicit sets of field names.
func (qs *QuerySet[T]) GroupByGroupingSets(sets ...[]string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if len(sets) == 0 {
		next.err = errs.ImproperlyConfigured("foundry: GroupByGroupingSets needs at least one set")
		return next
	}
	joins := pathJoins{prefix: "gb"}
	result := make([][]groupColumn, 0, len(sets))
	for _, names := range sets {
		columns, err := next.meta.groupColumns(names, &joins)
		if err != nil {
			next.err = err
			return next
		}
		result = append(result, columns)
	}
	next.groupBy = nil
	next.groupJoins = joins
	next.groupingSets = result
	return next
}

func (qs *QuerySet[T]) effectiveGroupingSets() [][]groupColumn {
	if len(qs.groupingSets) > 0 {
		return qs.groupingSets
	}
	if len(qs.groupBy) > 0 {
		return [][]groupColumn{qs.groupBy}
	}
	return nil
}

func (qs *QuerySet[T]) allGroupColumns() []groupColumn {
	seen := make(map[string]bool)
	var out []groupColumn
	for _, set := range qs.effectiveGroupingSets() {
		for _, column := range set {
			if !seen[column.key] {
				seen[column.key] = true
				out = append(out, column)
			}
		}
	}
	return out
}

// groupClause sets the GROUP BY or GROUPING SETS of statement.
func (qs *QuerySet[T]) groupClause(statement *query.Select) {
	if len(qs.groupingSets) == 0 {
		for _, column := range qs.groupBy {
			statement.GroupBy = append(statement.GroupBy, column.column)
		}
		return
	}
	statement.GroupingSets = make([][]query.Expr, 0, len(qs.groupingSets))
	for _, set := range qs.groupingSets {
		exprs := make([]query.Expr, 0, len(set))
		for _, column := range set {
			exprs = append(exprs, column.column)
		}
		statement.GroupingSets = append(statement.GroupingSets, exprs)
	}
}

// groupScope resolves the names used by Having and by the ordering of a
// grouped query.
type groupScope struct {
	meta       *ModelMeta
	columns    []groupColumn
	aggregates map[string]query.Expr
	joins      *pathJoins
	// rollup forbids columns that are not grouped themselves.
	rollup bool
	// extra lists the columns determined by a grouped one, which have to be
	// named in GROUP BY too.
	extra []query.Expr
}

func (g *groupScope) resolve(name string) (query.Expr, error) {
	if expr, ok := g.aggregates[name]; ok {
		return expr, nil
	}
	for _, column := range g.columns {
		if column.key == name {
			return column.column, nil
		}
	}
	column, _, err := g.meta.resolvePath(name, g.joins)
	if err != nil {
		return nil, errs.ImproperlyConfigured("foundry: %q is neither an aggregate nor a field of %s", name, g.meta.GoType.Name())
	}
	if g.grouped(column) {
		return column, nil
	}
	if !g.rollup && g.determined(name) {
		if !slices.Contains(g.extra, query.Expr(column)) {
			g.extra = append(g.extra, column)
		}
		return column, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: %q is not grouped: add it to GroupBy", name)
}

func (g *groupScope) grouped(column query.Column) bool {
	for _, candidate := range g.columns {
		if candidate.column == column {
			return true
		}
	}
	return false
}

// determined reports whether a grouped key fixes the value of path: the path
// goes through forward relations from a row whose primary key is grouped, so
// naming it in GROUP BY cannot split a group.
func (g *groupScope) determined(path string) bool {
	parts := strings.Split(path, "__")
	for i := len(parts) - 1; i >= 0; i-- {
		key := strings.Join(append(append([]string(nil), parts[:i]...), "pk"), "__")
		column, _, err := g.meta.resolvePath(key, g.joins)
		if err != nil || !g.grouped(column) {
			continue
		}
		current := g.meta
		for _, part := range parts[:i] {
			current = current.relatedModel(part)
			if current == nil {
				return false
			}
		}
		for j, part := range parts[i:] {
			field := current.FieldFor(part)
			if field == nil && part == "pk" && len(current.PK) == 1 {
				field = current.PK[0]
			}
			if field == nil || field.Relation == ManyToMany {
				return false
			}
			if i+j == len(parts)-1 {
				return true
			}
			if field.Relation != ForeignKey && field.Relation != OneToOne {
				return false
			}
			current = current.relatedModel(part)
			if current == nil {
				return false
			}
		}
	}
	return false
}

// relatedModel returns the model reached through a forward or reverse
// relation, or nil.
func (m *ModelMeta) relatedModel(name string) *ModelMeta {
	if field := m.FieldFor(name); field != nil {
		if field.Relation == "" || field.Target == nil {
			return nil
		}
		target, err := metaForType(field.Target)
		if err != nil {
			return nil
		}
		return target
	}
	owner, field, err := m.reverseRelation(name)
	if err != nil || field == nil {
		return nil
	}
	return owner
}

func (qs *QuerySet[T]) havingExpr(scope *groupScope) (query.Expr, error) {
	var conditions []query.Expr
	for _, term := range qs.having {
		name, operator := term.lookup, ""
		if at := strings.LastIndex(name, "__"); at >= 0 && havingOperators[name[at+2:]] {
			name, operator = name[:at], name[at+2:]
		}
		left, err := scope.resolve(name)
		if err != nil {
			return nil, err
		}
		condition, err := compareExpr(left, operator, term.value)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, qs.meta.qualify(condition))
	}
	return andAll(conditions), nil
}

var havingOperators = map[string]bool{
	"exact": true, "gt": true, "gte": true, "lt": true, "lte": true, "in": true, "range": true, "isnull": true,
}

// Annotate computes aggregates grouped by the fields selected with GroupBy.
// Without GroupBy it behaves like Aggregate and returns a single record.
// Aggregated fields may follow relations ("books__pages"). OrderBy, called
// after GroupBy, accepts the aggregate names and the grouped fields.
//
//	rows, err := foundry.Objects[Post]().
//		GroupBy("Author").
//		Annotate(ctx, foundry.Count("ID").As("posts"))
func (qs *QuerySet[T]) Annotate(ctx context.Context, aggregates ...Agg) ([]map[string]any, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	if !qs.grouped() {
		if len(qs.having) > 0 {
			return nil, errs.ImproperlyConfigured("foundry: Having needs GroupBy")
		}
		record, err := qs.Aggregate(ctx, aggregates...)
		if err != nil {
			return nil, err
		}
		return []map[string]any{record}, nil
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}
	statement, keys, err := qs.groupedStatement(aggregates, qs.orderingSet)
	if err != nil {
		return nil, err
	}
	statement.Limit = qs.limit
	statement.Offset = qs.offset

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

// groupedStatement builds the select of a grouped query, without its slice,
// and returns the record keys of its columns.
func (qs *QuerySet[T]) groupedStatement(aggregates []Agg, ordered bool) (*query.Select, []string, error) {
	joins := qs.groupJoins.clone()
	scope := &groupScope{
		meta: qs.meta, columns: qs.allGroupColumns(), joins: &joins,
		aggregates: make(map[string]query.Expr, len(aggregates)), rollup: len(qs.groupingSets) > 0,
	}
	columns := make([]query.SelectColumn, 0, len(scope.columns)+len(aggregates))
	keys := make([]string, 0, len(scope.columns)+len(aggregates))
	for _, column := range scope.columns {
		columns = append(columns, query.SelectColumn{Expr: column.column, Alias: column.key})
		keys = append(keys, column.key)
	}
	for _, aggregate := range aggregates {
		expr, alias, err := qs.meta.aggregateExpr(aggregate, &joins)
		if err != nil {
			return nil, nil, err
		}
		if slices.Contains(keys, alias) {
			return nil, nil, errs.ImproperlyConfigured("foundry: %q names two columns, rename the aggregate with As", alias)
		}
		expr = qs.meta.qualify(expr)
		scope.aggregates[alias] = expr
		columns = append(columns, query.SelectColumn{Expr: expr, Alias: alias})
		keys = append(keys, alias)
	}
	having, err := qs.havingExpr(scope)
	if err != nil {
		return nil, nil, err
	}
	var ordering []query.Order
	if ordered {
		for _, term := range qs.groupOrder {
			expr := term.expr
			switch {
			case expr != nil:
			case term.name == "?":
				expr = query.Random{}
			default:
				if aliased, found := qs.annotationFor(term.name); found {
					expr = aliased
				} else if expr, err = scope.resolve(term.name); err != nil {
					return nil, nil, err
				}
			}
			ordering = append(ordering, query.Order{
				Expr: qs.meta.qualify(expr), Desc: term.desc, NullsFirst: term.nullsFirst, NullsLast: term.nullsLast,
			})
		}
	}

	statement := qs.withoutOrderJoins().selectStatement(nil)
	statement.Columns = columns
	statement.Joins = append(slices.Clip(statement.Joins), joins.joins...)
	qs.groupClause(statement)
	statement.GroupBy = append(statement.GroupBy, scope.extra...)
	statement.Having = having
	statement.OrderBy = ordering
	statement.Limit = nil
	statement.Offset = 0
	statement.Distinct = false
	return statement, keys, nil
}

// countGroups counts the groups of a grouped query, ignoring its slice.
func (qs *QuerySet[T]) countGroups() (*query.Select, error) {
	groups, _, err := qs.groupedStatement(nil, false)
	if err != nil {
		return nil, err
	}
	return &query.Select{
		CTEs:    []query.CTE{{Name: "foundry_groups", Query: groups}},
		Columns: []query.SelectColumn{{Expr: query.Func{Name: "COUNT", Args: []query.Expr{query.Star{}}}}},
		From:    query.Table{Name: "foundry_groups"},
	}, nil
}
