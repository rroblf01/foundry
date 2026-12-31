package orm

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// F references another column, for example in an update expression:
//
//	foundry.Objects[Post]().Update(ctx, "views", foundry.F("views").Add(1))
type FRef struct {
	Name string
}

// F references a column by Go field name or column name.
func F(name string) *FRef {
	return &FRef{Name: name}
}

// FExpr is an arithmetic expression built from an F reference. Expressions
// nest: F("price").Sub(F("discount")).Mul(F("quantity")).
type FExpr struct {
	Column string
	// Left, when set, is the nested expression used instead of Column.
	Left  *FExpr
	Op    string
	Right any
}

// Add returns column + value.
func (f *FRef) Add(value any) *FExpr { return &FExpr{Column: f.Name, Op: "+", Right: value} }

// Sub returns column - value.
func (f *FRef) Sub(value any) *FExpr { return &FExpr{Column: f.Name, Op: "-", Right: value} }

// Mul returns column * value.
func (f *FRef) Mul(value any) *FExpr { return &FExpr{Column: f.Name, Op: "*", Right: value} }

// Div returns column / value. As in SQL, dividing two integers truncates on
// PostgreSQL and SQLite.
func (f *FRef) Div(value any) *FExpr { return &FExpr{Column: f.Name, Op: "/", Right: value} }

// Mod returns column % value.
func (f *FRef) Mod(value any) *FExpr { return &FExpr{Column: f.Name, Op: "%", Right: value} }

// Add returns expression + value.
func (e *FExpr) Add(value any) *FExpr { return &FExpr{Left: e, Op: "+", Right: value} }

// Sub returns expression - value.
func (e *FExpr) Sub(value any) *FExpr { return &FExpr{Left: e, Op: "-", Right: value} }

// Mul returns expression * value.
func (e *FExpr) Mul(value any) *FExpr { return &FExpr{Left: e, Op: "*", Right: value} }

// Div returns expression / value.
func (e *FExpr) Div(value any) *FExpr { return &FExpr{Left: e, Op: "/", Right: value} }

// Mod returns expression % value.
func (e *FExpr) Mod(value any) *FExpr { return &FExpr{Left: e, Op: "%", Right: value} }

func (e *FExpr) build(meta *ModelMeta) (query.Expr, error) {
	var left query.Expr
	var err error
	if e.Left != nil {
		left, err = e.Left.build(meta)
	} else {
		left, err = meta.Column(e.Column)
	}
	if err != nil {
		return nil, err
	}
	right, err := valueExpr(meta, e.Right)
	if err != nil {
		return nil, err
	}
	return query.Bin{Op: e.Op, Left: left, Right: right}, nil
}

// QExpr is a composable filter tree, the counterpart of Django's Q objects:
//
//	foundry.Q("published", true).Or(foundry.Q("author_id", 1))
type QExpr struct {
	pairs     []any
	children  []*QExpr
	connector string
	negated   bool
	// custom builds conditions that are not lookup pairs, such as Exists.
	custom func(*ModelMeta) (query.Expr, error)
}

// Q builds a filter from lookup pairs, exactly like Filter.
func Q(pairs ...any) *QExpr {
	return &QExpr{pairs: pairs, connector: "AND"}
}

// And groups this Q with others using AND.
func (q *QExpr) And(others ...*QExpr) *QExpr {
	return &QExpr{children: append([]*QExpr{q}, others...), connector: "AND"}
}

// Or groups this Q with others using OR.
func (q *QExpr) Or(others ...*QExpr) *QExpr {
	return &QExpr{children: append([]*QExpr{q}, others...), connector: "OR"}
}

// Not negates this Q.
func (q *QExpr) Not() *QExpr {
	clone := *q
	clone.negated = !q.negated
	return &clone
}

func (q *QExpr) build(meta *ModelMeta) (query.Expr, error) {
	exprs, err := meta.pairsToExpr(q.pairs)
	if err != nil {
		return nil, err
	}
	if q.custom != nil {
		built, err := q.custom(meta)
		if err != nil {
			return nil, err
		}
		exprs = append(exprs, built)
	}
	for _, child := range q.children {
		childExpr, err := child.build(meta)
		if err != nil {
			return nil, err
		}
		if childExpr != nil {
			exprs = append(exprs, childExpr)
		}
	}
	var result query.Expr
	switch len(exprs) {
	case 0:
		return nil, nil
	case 1:
		result = exprs[0]
	default:
		if q.connector == "OR" {
			result = query.Or{Exprs: exprs}
		} else {
			result = query.And{Exprs: exprs}
		}
	}
	if q.negated {
		result = meta.negate(result)
	}
	return result, nil
}

// pairsToExpr converts alternating lookup/value arguments into AND-ed
// expressions.
func (m *ModelMeta) pairsToExpr(pairs []any) ([]query.Expr, error) {
	if len(pairs)%2 != 0 {
		return nil, errs.ImproperlyConfigured(
			"foundry: filter arguments must be lookup/value pairs, got %d values", len(pairs))
	}
	exprs := make([]query.Expr, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		lookup, ok := pairs[i].(string)
		if !ok {
			return nil, errs.ImproperlyConfigured(
				"foundry: filter lookup %d must be a string, got %T", i/2, pairs[i])
		}
		expr, err := m.buildCondition(lookup, pairs[i+1])
		if err != nil {
			return nil, err
		}
		exprs = append(exprs, expr)
	}
	return exprs, nil
}

// derefValue reads through pointers to plain values and times, which nullable
// model fields use, so that filtering by &n means filtering by n. A nil pointer
// is nil.
func derefValue(value any) any {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Pointer {
		return value
	}
	if rv.IsNil() {
		return nil
	}
	if element := rv.Elem(); element.Kind() != reflect.Struct || element.Type() == reflect.TypeOf(time.Time{}) {
		return derefValue(element.Interface())
	}
	return value
}

func (m *ModelMeta) buildCondition(lookup string, value any) (query.Expr, error) {
	value = derefValue(value)
	parts := strings.Split(lookup, "__")
	if len(parts) == 0 || parts[0] == "" {
		return nil, errs.ImproperlyConfigured("foundry: empty lookup")
	}
	field := m.FieldFor(parts[0])
	if field == nil && parts[0] == "pk" && len(m.PK) == 1 {
		field = m.PK[0]
	}
	if field == nil {
		relation, err := m.compositeRelation(parts[0])
		if err != nil {
			return nil, err
		}
		if relation != nil {
			return m.compositeCondition(relation, parts[1:], value)
		}
		expr, found, err := m.reverseCondition(parts[0], parts[1:], value)
		if found || err != nil {
			return expr, err
		}
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", m.GoType.Name(), parts[0])
	}
	if field.Relation == ForeignKey || field.Relation == OneToOne {
		return m.foreignKeyCondition(field, parts[1:], value)
	}
	if field.Relation == ManyToMany {
		return m.manyToManyCondition(field, parts[1:], value)
	}
	if field.Type == JSONField && len(parts) > 1 {
		operator := ""
		pathEnd := len(parts)
		if isLookupOperator(parts[len(parts)-1]) {
			operator = parts[len(parts)-1]
			pathEnd--
		}
		if pathEnd > 1 {
			extracted := query.JSONExtract{
				Expr: query.Column{Name: field.Column},
				Path: append([]string(nil), parts[1:pathEnd]...),
			}
			return m.buildJSONCondition(extracted, operator, value)
		}
	}
	if len(parts) > 1 && isTransform(parts[1]) {
		return m.transformCondition(field, parts[1], parts[2:], value)
	}
	if len(parts) > 2 {
		return nil, errs.ImproperlyConfigured("foundry: nested lookup %q is not supported yet", lookup)
	}
	operator := ""
	if len(parts) == 2 {
		operator = parts[1]
	}
	column := query.Column{Name: field.Column}
	if field.Type == GeometryField || field.Type == PointField {
		if expr, handled, err := m.geometryCondition(field, column, operator, value); handled || err != nil {
			return expr, err
		}
	}

	switch operator {
	case "", "exact":
		if value == nil {
			return query.IsNull{Expr: column}, nil
		}
		right, err := m.lookupValue(field, value)
		if err != nil {
			return nil, err
		}
		return query.Cmp{Op: "=", Left: column, Right: right}, nil

	case "iexact":
		pattern, err := likeValue(value)
		if err != nil {
			return nil, err
		}
		// A whole-value match: % and _ in the value are ordinary characters.
		return query.Like{Expr: column, Pattern: query.Value{V: escapeLike(pattern)}, Insensitive: true, Escape: `\`}, nil

	case "contains", "icontains", "startswith", "istartswith", "endswith", "iendswith":
		pattern, err := likeValue(value)
		if err != nil {
			return nil, err
		}
		pattern = escapeLike(pattern)
		switch operator {
		case "contains", "icontains":
			pattern = "%" + pattern + "%"
		case "startswith", "istartswith":
			pattern += "%"
		default:
			pattern = "%" + pattern
		}
		return query.Like{
			Expr:        column,
			Pattern:     query.Value{V: pattern},
			Insensitive: strings.HasPrefix(operator, "i"),
			Escape:      `\`,
		}, nil

	case "trigram_similar", "trigram", "trigram_word_similar", "trigram_strict_word_similar":
		text, ok := value.(string)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: %s expects a string, got %T", operator, value)
		}
		operatorSQL := "%"
		switch operator {
		case "trigram_word_similar":
			operatorSQL = "%>"
		case "trigram_strict_word_similar":
			operatorSQL = "%>>"
		}
		return query.Cmp{Op: operatorSQL, Left: column, Right: query.Value{V: text}}, nil

	case "in":
		if expr, ok, err := subqueryIn(column, value); ok {
			return expr, err
		}
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		exprs := make([]query.Expr, 0, len(values))
		for _, item := range values {
			right, err := m.lookupValue(field, item)
			if err != nil {
				return nil, err
			}
			exprs = append(exprs, right)
		}
		return query.In{Expr: column, Values: exprs}, nil

	case "gt", "gte", "lt", "lte":
		right, err := m.lookupValue(field, value)
		if err != nil {
			return nil, err
		}
		operatorSQL := map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[operator]
		return query.Cmp{Op: operatorSQL, Left: column, Right: right}, nil

	case "range":
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		if len(values) != 2 {
			return nil, errs.ImproperlyConfigured("foundry: range lookup needs two values, got %d", len(values))
		}
		low, err := m.lookupValue(field, values[0])
		if err != nil {
			return nil, err
		}
		high, err := m.lookupValue(field, values[1])
		if err != nil {
			return nil, err
		}
		return query.Between{Expr: column, Low: low, High: high}, nil

	case "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		return query.IsNull{Expr: column, Not: !flag}, nil

	case "regex", "iregex":
		right, err := m.lookupValue(field, value)
		if err != nil {
			return nil, err
		}
		operatorSQL := "~"
		if operator == "iregex" {
			operatorSQL = "~*"
		}
		return query.Cmp{Op: operatorSQL, Left: column, Right: right}, nil

	}
	return nil, errs.ImproperlyConfigured("foundry: unsupported lookup %q", operator)
}

// Distance is a geometry and a distance for distance lookups.
type Distance struct {
	Geometry any
	Value    float64
}

func (m *ModelMeta) geometryCondition(field *Field, column query.Column, operator string, value any) (query.Expr, bool, error) {
	functions := map[string]string{
		"contains": "ST_Contains", "within": "ST_Within", "intersects": "ST_Intersects",
		"disjoint": "ST_Disjoint", "equals": "ST_Equals", "overlaps": "ST_Overlaps",
		"touches": "ST_Touches", "crosses": "ST_Crosses", "covers": "ST_Covers",
		"coveredby": "ST_CoveredBy", "bbcontains": "ST_Contains", "bboverlaps": "ST_Intersects",
	}
	if function, ok := functions[operator]; ok {
		right, err := m.lookupValue(field, value)
		if err != nil {
			return nil, true, err
		}
		return query.Func{Name: function, Args: []query.Expr{column, right}}, true, nil
	}
	distanceOperators := map[string]string{
		"distance_lt": "<", "distance_lte": "<=", "distance_gt": ">", "distance_gte": ">=",
	}
	distance, isDistance := value.(Distance)
	if !isDistance {
		if pair, ok := value.([]any); ok && len(pair) == 2 {
			var distanceValue float64
			switch typed := pair[1].(type) {
			case float64:
				distanceValue = typed
			case float32:
				distanceValue = float64(typed)
			case int:
				distanceValue = float64(typed)
			case int64:
				distanceValue = float64(typed)
			}
			distance = Distance{Geometry: pair[0], Value: distanceValue}
			isDistance = true
		}
	}
	if operator == "dwithin" && isDistance {
		right, err := m.lookupValue(field, distance.Geometry)
		if err != nil {
			return nil, true, err
		}
		return query.Func{Name: "ST_DWithin", Args: []query.Expr{column, right, query.Value{V: distance.Value}}}, true, nil
	}
	if comparison, ok := distanceOperators[operator]; ok {
		if !isDistance {
			return nil, true, errs.ImproperlyConfigured("foundry: %s needs orm.Distance or [geometry, distance]", operator)
		}
		right, err := m.lookupValue(field, distance.Geometry)
		if err != nil {
			return nil, true, err
		}
		return query.Cmp{
			Op:    comparison,
			Left:  query.Func{Name: "ST_Distance", Args: []query.Expr{column, right}},
			Right: query.Value{V: distance.Value},
		}, true, nil
	}
	return nil, false, nil
}

func isLookupOperator(operator string) bool {
	switch operator {
	case "", "exact", "iexact", "contains", "icontains", "startswith", "istartswith",
		"endswith", "iendswith", "in", "gt", "gte", "lt", "lte", "range", "isnull",
		"regex", "iregex", "trigram_similar", "trigram", "trigram_word_similar",
		"trigram_strict_word_similar", "year", "month", "day", "hour", "minute", "second",
		"week", "quarter", "iso_year", "iso_week", "day_of_year", "week_day",
		"date", "time", "within", "intersects", "crosses", "disjoint", "equals",
		"overlaps", "touches", "covers", "coveredby", "bbcontains", "bboverlaps",
		"distance_lt", "distance_lte", "distance_gt", "distance_gte", "dwithin":
		return true
	}
	return false
}

func jsonText(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func (m *ModelMeta) buildJSONCondition(extracted query.Expr, operator string, value any) (query.Expr, error) {
	switch operator {
	case "", "exact":
		if value == nil {
			return query.IsNull{Expr: extracted}, nil
		}
		return query.Cmp{Op: "=", Left: extracted, Right: query.Value{V: jsonText(value)}}, nil
	case "iexact":
		pattern := escapeLike(jsonText(value))
		return query.Like{Expr: extracted, Pattern: query.Value{V: pattern}, Insensitive: true, Escape: `\`}, nil
	case "contains", "icontains", "startswith", "istartswith", "endswith", "iendswith":
		pattern := escapeLike(jsonText(value))
		switch operator {
		case "contains", "icontains":
			pattern = "%" + pattern + "%"
		case "startswith", "istartswith":
			pattern += "%"
		default:
			pattern = "%" + pattern
		}
		return query.Like{
			Expr:        extracted,
			Pattern:     query.Value{V: pattern},
			Insensitive: strings.HasPrefix(operator, "i"),
			Escape:      `\`,
		}, nil
	case "in":
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		exprs := make([]query.Expr, 0, len(values))
		for _, item := range values {
			exprs = append(exprs, query.Value{V: jsonText(item)})
		}
		return query.In{Expr: extracted, Values: exprs}, nil
	case "gt", "gte", "lt", "lte":
		operatorSQL := map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[operator]
		return query.Cmp{Op: operatorSQL, Left: extracted, Right: query.Value{V: jsonText(value)}}, nil
	case "range":
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		if len(values) != 2 {
			return nil, errs.ImproperlyConfigured("foundry: range lookup needs two values, got %d", len(values))
		}
		return query.Between{
			Expr: extracted,
			Low:  query.Value{V: jsonText(values[0])},
			High: query.Value{V: jsonText(values[1])},
		}, nil
	case "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		return query.IsNull{Expr: extracted, Not: !flag}, nil
	case "regex", "iregex":
		operatorSQL := "~"
		if operator == "iregex" {
			operatorSQL = "~*"
		}
		return query.Cmp{Op: operatorSQL, Left: extracted, Right: query.Value{V: jsonText(value)}}, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: unsupported JSON lookup %q", operator)
}

// lookupValue turns a filter value into an IR expression, honouring F
// references and field-specific formatting.
func valueExpr(meta *ModelMeta, value any) (query.Expr, error) {
	switch typed := value.(type) {
	case FRef:
		return meta.Column(typed.Name)
	case *FRef:
		return meta.Column(typed.Name)
	case *FExpr:
		return typed.build(meta)
	case Expr:
		return typed.buildExpr(meta)
	}
	return query.Value{V: value}, nil
}

func (m *ModelMeta) lookupValue(field *Field, value any) (query.Expr, error) {
	switch typed := value.(type) {
	case FRef:
		column, err := m.Column(typed.Name)
		if err != nil {
			return nil, err
		}
		return column, nil
	case *FRef:
		column, err := m.Column(typed.Name)
		if err != nil {
			return nil, err
		}
		return column, nil
	case *FExpr:
		return typed.build(m)
	case Expr:
		return typed.buildExpr(m)
	}
	normalized, err := normalizeValue(field, value)
	if err != nil {
		return nil, err
	}
	return query.Value{V: normalized}, nil
}

func normalizeValue(field *Field, value any) (any, error) {
	value = derefValue(value)
	if value == nil {
		return nil, nil
	}
	switch field.Type {
	case RasterField:
		switch typed := value.(type) {
		case string, []byte:
			return typed, nil
		}
		if marshaler, ok := value.(interface{ MarshalText() ([]byte, error) }); ok {
			text, err := marshaler.MarshalText()
			if err != nil {
				return nil, err
			}
			return string(text), nil
		}
	case DateField:
		if t, ok := value.(time.Time); ok {
			return t.Format("2006-01-02"), nil
		}
	case DateTimeField:
		if t, ok := value.(time.Time); ok {
			return t.UTC().Format("2006-01-02 15:04:05.999999999Z07:00"), nil
		}
	case TimeField:
		if t, ok := value.(time.Time); ok {
			return t.Format("15:04:05.999999999"), nil
		}
	case JSONField:
		switch value.(type) {
		case string, []byte:
			return value, nil
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("foundry: marshal JSON lookup value: %w", err)
		}
		return encoded, nil
	}
	return value, nil
}

func likeValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case fmt.Stringer:
		return typed.String(), nil
	}
	return "", errs.ImproperlyConfigured("foundry: string lookup expects a string, got %T", value)
}

func escapeLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func sliceValues(value any) ([]any, error) {
	if value == nil {
		return nil, nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, errs.ImproperlyConfigured("foundry: this lookup expects a slice, got %T", value)
	}
	values := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		values[i] = rv.Index(i).Interface()
	}
	return values, nil
}

// foreignKeyCondition handles direct, id and traversing lookups on a foreign
// key. Traversing lookups use a subquery, which keeps the SQL simple and works
// at any depth.
func (m *ModelMeta) foreignKeyCondition(field *Field, rest []string, value any) (query.Expr, error) {
	column := query.Column{Name: field.Column}
	targetMeta, err := metaForType(field.Target)
	if err != nil {
		return nil, err
	}
	if len(targetMeta.PK) > 1 {
		return m.compositeForeignKeyCondition(field, column, rest, value, targetMeta)
	}
	if len(rest) == 0 {
		if expression, ok := value.(Expr); ok {
			right, err := expression.buildExpr(m)
			if err != nil {
				return nil, err
			}
			return query.Cmp{Op: "=", Left: column, Right: right}, nil
		}
		id, err := relationID(value)
		if err != nil {
			return nil, err
		}
		id, err = targetMeta.coerceRelationKey(id)
		if err != nil {
			return nil, err
		}
		if keyIsZero(id) {
			return query.IsNull{Expr: column}, nil
		}
		return query.Cmp{Op: "=", Left: column, Right: query.Value{V: id}}, nil
	}
	switch rest[0] {
	case "exact":
		id, err := relationID(value)
		if err != nil {
			return nil, err
		}
		id, err = targetMeta.coerceRelationKey(id)
		if err != nil {
			return nil, err
		}
		return query.Cmp{Op: "=", Left: column, Right: query.Value{V: id}}, nil
	case "id", "pk":
		id, err := relationID(value)
		if err != nil {
			return nil, err
		}
		id, err = targetMeta.coerceRelationKey(id)
		if err != nil {
			return nil, err
		}
		return query.Cmp{Op: "=", Left: column, Right: query.Value{V: id}}, nil
	case "in":
		if expr, ok, err := subqueryIn(column, value); ok {
			return expr, err
		}
		values, err := sliceValues(value)
		if err != nil {
			return nil, err
		}
		exprs := make([]query.Expr, 0, len(values))
		for _, item := range values {
			id, err := relationID(item)
			if err != nil {
				return nil, err
			}
			id, err = targetMeta.coerceRelationKey(id)
			if err != nil {
				return nil, err
			}
			exprs = append(exprs, query.Value{V: id})
		}
		return query.In{Expr: column, Values: exprs}, nil
	case "isnull":
		flag, ok := value.(bool)
		if !ok {
			return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
		}
		return query.IsNull{Expr: column, Not: !flag}, nil
	}
	target, err := metaForType(field.Target)
	if err != nil {
		return nil, err
	}
	inner, err := target.buildCondition(strings.Join(rest, "__"), value)
	if err != nil {
		return nil, err
	}
	return query.InSubquery{
		Expr: column,
		Query: &query.Select{
			Columns: []query.SelectColumn{{Expr: query.Column{Table: target.Table, Name: target.PK[0].Column}}},
			From:    query.Table{Name: target.Table},
			Where:   qualify(inner, target.Table),
		},
	}, nil
}

func (m *ModelMeta) compositeForeignKeyCondition(field *Field, column query.Column, rest []string, value any, targetMeta *ModelMeta) (query.Expr, error) {
	if len(rest) > 0 {
		switch rest[0] {
		case "exact", "id", "pk":
			if len(rest) > 1 {
				return nil, errs.ImproperlyConfigured("foundry: unsupported lookup on composite relation %s", field.GoName)
			}
		case "isnull":
			flag, ok := value.(bool)
			if !ok {
				return nil, errs.ImproperlyConfigured("foundry: isnull expects a bool, got %T", value)
			}
			return query.IsNull{Expr: column, Not: !flag}, nil
		default:
			return nil, errs.ImproperlyConfigured(
				"foundry: nested lookup %q on composite relation %s is not supported", rest[0], field.GoName)
		}
	}
	if value == nil {
		return query.IsNull{Expr: column}, nil
	}
	keys, err := ParseRelationKeyValue(targetMeta, value)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 || pkIsZeroTuple(keys) {
		return query.IsNull{Expr: column}, nil
	}
	if err := coerceCompositeKeys(targetMeta, keys); err != nil {
		return nil, err
	}
	encoded, err := EncodeRelationKey(keys)
	if err != nil {
		return nil, err
	}
	return query.Cmp{Op: "=", Left: column, Right: query.Value{V: encoded}}, nil
}

// manyToManyCondition filters the owner by the related rows.
func (m *ModelMeta) manyToManyCondition(field *Field, rest []string, value any) (query.Expr, error) {
	target, err := metaForType(field.Target)
	if err != nil {
		return nil, err
	}
	var inner query.Expr
	if len(rest) == 0 {
		id, err := relationID(value)
		if err != nil {
			return nil, err
		}
		id, err = target.coerceRelationKey(id)
		if err != nil {
			return nil, err
		}
		inner = query.Cmp{
			Op:    "=",
			Left:  query.Column{Table: "t", Name: target.PK[0].Column},
			Right: query.Value{V: id},
		}
	} else {
		inner, err = target.buildCondition(strings.Join(rest, "__"), value)
		if err != nil {
			return nil, err
		}
		inner = qualify(inner, target.Table)
	}
	return query.InSubquery{
		Expr: query.Column{Name: m.PK[0].Column},
		Query: &query.Select{
			Columns: []query.SelectColumn{{Expr: query.Column{Table: "j", Name: field.OwnerColumn}}},
			From:    query.Table{Name: field.Through, Alias: "j"},
			Joins: []query.Join{{
				Type:  query.InnerJoin,
				Table: query.Table{Name: target.Table},
				On: query.Cmp{
					Op:    "=",
					Left:  query.Column{Table: "j", Name: field.TargetColumn},
					Right: query.Column{Table: target.Table, Name: target.PK[0].Column},
				},
			}},
			Where: inner,
		},
	}, nil
}

// relationID extracts the primary key from an id value or a model pointer.
func relationID(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, nil
		}
		if _, ok := lookupMeta(rv.Type().Elem()); ok {
			meta, err := metaForType(rv.Type().Elem())
			if err != nil {
				return nil, err
			}
			keys := meta.pkValues(rv.Elem())
			if len(keys) != 1 {
				return nil, errs.ImproperlyConfigured(
					"foundry: relation filters do not support composite primary keys")
			}
			return keys[0], nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		if key := rv.FieldByName("Key"); key.IsValid() && key.Kind() == reflect.Interface && !key.IsNil() {
			return key.Interface(), nil
		}
		if id := rv.FieldByName("ID"); id.IsValid() && id.Kind() == reflect.Int64 && id.Int() != 0 {
			return id.Int(), nil
		}
	}
	switch v := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64,
		float32, float64, string:
		return v, nil
	}
	return nil, errs.ImproperlyConfigured(
		"foundry: relation filter expects an id or a model pointer, got %T", value)
}
