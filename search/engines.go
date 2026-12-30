package search

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/rroblf01/foundry/v3/orm"
)

// PostgresRankedConfig is PostgresRanked with an explicit PostgreSQL text
// search configuration (for example "english" or "spanish"). The dictionary
// name is validated because it is embedded in SQL.
func PostgresRankedConfig[T any](ctx context.Context, config, term string, fields ...string) ([]T, error) {
	config, err := validateDictionary(config)
	if err != nil {
		return nil, err
	}
	return postgresRanked[T](ctx, config, term, fields...)
}

// PostgresCountConfig is PostgresCount with an explicit text search
// configuration.
func PostgresCountConfig[T any](ctx context.Context, config, term string, fields ...string) (int64, error) {
	config, err := validateDictionary(config)
	if err != nil {
		return 0, err
	}
	return postgresCount[T](ctx, config, term, fields...)
}

func validateDictionary(config string) (string, error) {
	config = strings.TrimSpace(config)
	if config == "" {
		return "simple", nil
	}
	for i, r := range config {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return "", fmt.Errorf("search: invalid text search configuration %q", config)
	}
	return config, nil
}

func postgresRanked[T any](ctx context.Context, config, term string, fields ...string) ([]T, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().All(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "postgres") {
		return nil, fmt.Errorf("search: PostgreSQL full-text search requires PostgreSQL")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return nil, err
	}
	dialect := connection.Dialect()
	vector := vectorExpressionConfig(dialect, selected, config)
	table := dialect.QuoteIdent(schema.Table)
	placeholder := dialect.Placeholder(1)
	pk := primaryKeyColumn(dialect, schema)
	order := "ts_rank(" + vector + ", plainto_tsquery('" + config + "', " + placeholder + ")) DESC"
	if pk != "" {
		order += ", " + pk + " ASC"
	}
	statement := fmt.Sprintf(`SELECT * FROM %s
		WHERE %s @@ plainto_tsquery('%s', %s)
		ORDER BY %s`, table, vector, config, placeholder, order)
	return orm.Raw[T](ctx, statement, term)
}

func postgresCount[T any](ctx context.Context, config, term string, fields ...string) (int64, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().Count(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return 0, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return 0, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "postgres") {
		return 0, fmt.Errorf("search: PostgreSQL full-text search requires PostgreSQL")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return 0, err
	}
	dialect := connection.Dialect()
	vector := vectorExpressionConfig(dialect, selected, config)
	placeholder := dialect.Placeholder(1)
	statement := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s @@ plainto_tsquery('%s', %s)`,
		dialect.QuoteIdent(schema.Table), vector, config, placeholder)
	rows, err := connection.Query(ctx, statement, term)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

func primaryKeyColumn(dialect interface{ QuoteIdent(string) string }, schema orm.SchemaModel) string {
	if len(schema.PrimaryKey) > 0 {
		return dialect.QuoteIdent(schema.PrimaryKey[0])
	}
	for _, field := range schema.Fields {
		if field.PrimaryKey {
			return dialect.QuoteIdent(field.Column)
		}
	}
	return ""
}

func vectorExpressionConfig(dialect interface{ QuoteIdent(string) string }, fields []orm.SchemaField, config string) string {
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = "coalesce(" + dialect.QuoteIdent(field.Column) + ", '')"
	}
	return "to_tsvector('" + config + "', " + strings.Join(parts, " || ' ' || ") + ")"
}

// MySQLRanked runs a MySQL/MariaDB FULLTEXT search using MATCH ... AGAINST in
// natural language mode and orders by relevance. The table needs a FULLTEXT
// index over the selected columns. Table and column names come from the model
// schema.
func MySQLRanked[T any](ctx context.Context, term string, fields ...string) ([]T, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().All(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "mysql") {
		return nil, fmt.Errorf("search: MySQLRanked requires MySQL or MariaDB")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return nil, err
	}
	dialect := connection.Dialect()
	match := matchExpression(dialect, selected)
	placeholder := dialect.Placeholder(1)
	table := dialect.QuoteIdent(schema.Table)
	order := "MATCH(" + match + ") AGAINST (" + placeholder + " IN NATURAL LANGUAGE MODE) DESC"
	if pk := primaryKeyColumn(dialect, schema); pk != "" {
		order += ", " + pk + " ASC"
	}
	statement := fmt.Sprintf(`SELECT * FROM %s
		WHERE MATCH(%s) AGAINST (%s IN NATURAL LANGUAGE MODE)
		ORDER BY %s`, table, match, placeholder, order)
	return orm.Raw[T](ctx, statement, term, term)
}

// MySQLCount counts MySQL/MariaDB FULLTEXT matches.
func MySQLCount[T any](ctx context.Context, term string, fields ...string) (int64, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().Count(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return 0, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return 0, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "mysql") {
		return 0, fmt.Errorf("search: MySQLRanked requires MySQL or MariaDB")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return 0, err
	}
	dialect := connection.Dialect()
	statement := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE MATCH(%s) AGAINST (%s IN NATURAL LANGUAGE MODE)`,
		dialect.QuoteIdent(schema.Table), matchExpression(dialect, selected), dialect.Placeholder(1))
	rows, err := connection.Query(ctx, statement, term)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

func matchExpression(dialect interface{ QuoteIdent(string) string }, fields []orm.SchemaField) string {
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = dialect.QuoteIdent(field.Column)
	}
	return strings.Join(parts, ", ")
}

// SQLiteRanked queries a SQLite FTS5 virtual table with MATCH and orders the
// matches with Rank. The model's table must be created as
// `CREATE VIRTUAL TABLE ... USING fts5(...)`; fields default to all text
// fields. It returns an error on non-SQLite connections.
func SQLiteRanked[T any](ctx context.Context, term string, fields ...string) ([]T, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().All(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "sqlite") {
		return nil, fmt.Errorf("search: SQLiteRanked requires SQLite")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return nil, err
	}
	dialect := connection.Dialect()
	table := dialect.QuoteIdent(schema.Table)
	var condition string
	args := make([]any, 0, len(selected))
	placeholder := dialect.Placeholder(1)
	if len(fields) == 0 {
		condition = table + " MATCH " + placeholder
		args = append(args, term)
	} else {
		parts := make([]string, 0, len(selected))
		for _, field := range selected {
			parts = append(parts, dialect.QuoteIdent(field.Column)+" MATCH "+placeholder)
			args = append(args, term)
		}
		condition = "(" + strings.Join(parts, " OR ") + ")"
	}
	statement := fmt.Sprintf(`SELECT * FROM %s WHERE %s`, table, condition)
	items, err := orm.Raw[T](ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	return Rank(items, term, fields...), nil
}

// PortableRanked filters with Filter and orders the matches with Rank. It
// works on every backend, including SQLite without FTS, at the cost of loading
// all matching rows for scoring.
func PortableRanked[T any](ctx context.Context, term string, fields ...string) ([]T, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().All(ctx)
	}
	items, err := Filter(orm.Objects[T](), term, fields...).All(ctx)
	if err != nil {
		return nil, err
	}
	return Rank(items, term, fields...), nil
}

// Rank orders already-loaded items by a simple portable relevance score:
// term tokens are matched case-insensitively in the selected fields, and
// earlier fields weigh more. Items with equal scores keep their input order.
func Rank[T any](items []T, term string, fields ...string) []T {
	if len(items) < 2 {
		return append([]T(nil), items...)
	}
	tokens := searchTokens(term)
	if len(tokens) == 0 {
		return append([]T(nil), items...)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return append([]T(nil), items...)
	}
	selected, err := columns(schema, fields)
	if err != nil {
		selected = schemaFieldsByName(schema, fields)
	}
	type scored struct {
		item  T
		score float64
		index int
	}
	ranked := make([]scored, len(items))
	for i := range items {
		value := reflect.ValueOf(&items[i]).Elem()
		score := 0.0
		for fieldIndex, field := range selected {
			fieldValue := value.FieldByName(field.Name)
			// Nullable fields are pointers: score the text, not the address.
			for fieldValue.Kind() == reflect.Pointer {
				fieldValue = fieldValue.Elem()
			}
			if !fieldValue.IsValid() {
				continue
			}
			text := strings.ToLower(fmt.Sprint(fieldValue.Interface()))
			weight := float64(len(selected) - fieldIndex)
			for _, token := range tokens {
				score += float64(strings.Count(text, token)) * weight
			}
		}
		ranked[i] = scored{item: items[i], score: score, index: i}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			return ranked[i].index < ranked[j].index
		}
		return ranked[i].score > ranked[j].score
	})
	out := make([]T, len(items))
	for i := range ranked {
		out[i] = ranked[i].item
	}
	return out
}

func schemaFieldsByName(schema orm.SchemaModel, fields []string) []orm.SchemaField {
	byName := make(map[string]orm.SchemaField, len(schema.Fields))
	for _, field := range schema.Fields {
		byName[strings.ToLower(field.Name)] = field
		byName[strings.ToLower(field.Column)] = field
	}
	out := make([]orm.SchemaField, 0, len(fields))
	for _, name := range fields {
		if field, ok := byName[strings.ToLower(name)]; ok {
			out = append(out, field)
		}
	}
	return out
}

func searchTokens(term string) []string {
	seen := make(map[string]bool)
	var tokens []string
	for _, token := range strings.FieldsFunc(strings.ToLower(term), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if token != "" && !seen[token] {
			seen[token] = true
			tokens = append(tokens, token)
		}
	}
	return tokens
}
