package query

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
)

// Compile renders a statement for the given dialect and returns the SQL text
// together with the ordered query arguments. Values are always emitted as
// placeholders, never interpolated, which removes SQL injection from the ORM.
func Compile(dialect db.Dialect, statement Statement) (string, []any, error) {
	c := &compiler{dialect: dialect}
	var b strings.Builder
	if err := c.statement(&b, statement); err != nil {
		return "", nil, err
	}
	return b.String(), c.args, nil
}

type compiler struct {
	dialect db.Dialect
	args    []any
}

func (c *compiler) placeholder(value any) string {
	c.args = append(c.args, value)
	return c.dialect.Placeholder(len(c.args))
}

func (c *compiler) quote(name string) string {
	return c.dialect.QuoteIdent(name)
}

func (c *compiler) statement(b *strings.Builder, statement Statement) error {
	switch s := statement.(type) {
	case *Select:
		return c.selectStmt(b, s)
	case *Insert:
		return c.insertStmt(b, s)
	case *Update:
		return c.updateStmt(b, s)
	case *Delete:
		return c.deleteStmt(b, s)
	case *CreateTable:
		return c.createTableStmt(b, s)
	case *DropTable:
		b.WriteString("DROP TABLE ")
		if s.IfExists {
			b.WriteString("IF EXISTS ")
		}
		b.WriteString(c.quote(s.Name))
		return nil
	case *CreateIndex:
		return c.createIndexStmt(b, s)
	case *DropIndex:
		if strings.EqualFold(c.dialect.Name(), "mysql") && s.Table != "" {
			b.WriteString("DROP INDEX ")
			b.WriteString(c.quote(s.Name))
			b.WriteString(" ON ")
			b.WriteString(c.quote(s.Table))
			return nil
		}
		b.WriteString("DROP INDEX ")
		if s.IfExists {
			b.WriteString("IF EXISTS ")
		}
		b.WriteString(c.quote(s.Name))
		return nil
	case *AddColumn:
		b.WriteString("ALTER TABLE ")
		b.WriteString(c.quote(s.Table))
		b.WriteString(" ADD COLUMN ")
		if err := c.columnDef(b, s.Column); err != nil {
			return err
		}
		if strings.EqualFold(c.dialect.Name(), "mysql") && s.Column.References != nil {
			b.WriteString(", ADD CONSTRAINT ")
			b.WriteString(c.quote(relationConstraintName(s.Table + "_" + s.Column.Name + "_fkey")))
			b.WriteString(" FOREIGN KEY (")
			b.WriteString(c.quote(s.Column.Name))
			b.WriteString(") REFERENCES ")
			b.WriteString(c.quote(s.Column.References.Table))
			b.WriteString(" (")
			b.WriteString(c.quote(s.Column.References.Column))
			b.WriteString(")")
			if action := NormalizeOnDelete(s.Column.References.OnDelete); action != "" {
				b.WriteString(" ON DELETE ")
				b.WriteString(action)
			}
		}
		return nil
	case *RenameColumn:
		b.WriteString("ALTER TABLE ")
		b.WriteString(c.quote(s.Table))
		b.WriteString(" RENAME COLUMN ")
		b.WriteString(c.quote(s.From))
		b.WriteString(" TO ")
		b.WriteString(c.quote(s.To))
		return nil
	case *AlterColumn:
		// Portable SQL (PostgreSQL and SQLite) for the common cases.
		b.WriteString("ALTER TABLE ")
		b.WriteString(c.quote(s.Table))
		b.WriteString(" ALTER COLUMN ")
		b.WriteString(c.quote(s.Column.Name))
		b.WriteString(" TYPE ")
		b.WriteString(s.Column.Type)
		return nil
	case *DropColumn:
		b.WriteString("ALTER TABLE ")
		b.WriteString(c.quote(s.Table))
		b.WriteString(" DROP COLUMN ")
		b.WriteString(c.quote(s.Name))
		return nil
	default:
		return fmt.Errorf("query: unsupported statement %T", statement)
	}
}

func (c *compiler) table(b *strings.Builder, t Table) {
	b.WriteString(c.quote(t.Name))
	if t.Alias != "" {
		b.WriteString(" AS ")
		b.WriteString(c.quote(t.Alias))
	}
}

func (c *compiler) fromTable(b *strings.Builder, t Table) error {
	if t.Query == nil {
		c.table(b, t)
		return nil
	}
	b.WriteString("(")
	if err := c.selectStmt(b, t.Query); err != nil {
		return err
	}
	b.WriteString(")")
	if t.Alias != "" {
		b.WriteString(" AS ")
		b.WriteString(c.quote(t.Alias))
	}
	return nil
}

func (c *compiler) orderBy(b *strings.Builder, orders []Order) error {
	isMySQL := strings.EqualFold(c.dialect.Name(), "mysql")
	for i, order := range orders {
		if i > 0 {
			b.WriteString(", ")
		}
		if isMySQL && (order.NullsFirst || order.NullsLast) {
			b.WriteString("(")
			if err := c.expr(b, order.Expr); err != nil {
				return err
			}
			b.WriteString(" IS NULL) ")
			if order.NullsFirst {
				b.WriteString("DESC")
			} else {
				b.WriteString("ASC")
			}
			b.WriteString(", ")
		}
		if err := c.expr(b, order.Expr); err != nil {
			return err
		}
		if order.Desc {
			b.WriteString(" DESC")
		} else {
			b.WriteString(" ASC")
		}
		if !isMySQL {
			if order.NullsFirst {
				b.WriteString(" NULLS FIRST")
			} else if order.NullsLast {
				b.WriteString(" NULLS LAST")
			}
		}
	}
	return nil
}

func (c *compiler) selectStmt(b *strings.Builder, s *Select) error {
	if len(s.SetOps) > 0 {
		return c.setOpsStmt(b, s)
	}
	if len(s.CTEs) > 0 {
		b.WriteString("WITH ")
		if s.WithRecursive {
			b.WriteString("RECURSIVE ")
		}
		for i, cte := range s.CTEs {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(c.quote(cte.Name))
			if len(cte.Columns) > 0 {
				b.WriteString(" (")
				for j, column := range cte.Columns {
					if j > 0 {
						b.WriteString(", ")
					}
					b.WriteString(c.quote(column))
				}
				b.WriteString(")")
			}
			b.WriteString(" AS (")
			if err := c.selectStmt(b, cte.Query); err != nil {
				return err
			}
			b.WriteString(")")
		}
		b.WriteString(" ")
	}
	b.WriteString("SELECT ")
	if s.Distinct {
		b.WriteString("DISTINCT ")
	}
	if len(s.Columns) == 0 {
		b.WriteString("*")
	} else {
		for i, column := range s.Columns {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := c.expr(b, column.Expr); err != nil {
				return err
			}
			if column.Alias != "" {
				b.WriteString(" AS ")
				b.WriteString(c.quote(column.Alias))
			}
		}
	}

	if s.From.Name != "" || s.From.Query != nil {
		b.WriteString(" FROM ")
		if err := c.fromTable(b, s.From); err != nil {
			return err
		}
	}
	for _, join := range s.Joins {
		joinType := join.Type
		if joinType == "" {
			joinType = InnerJoin
		}
		b.WriteString(" ")
		b.WriteString(string(joinType))
		b.WriteString(" JOIN ")
		if err := c.fromTable(b, join.Table); err != nil {
			return err
		}
		if join.On != nil {
			b.WriteString(" ON ")
			if err := c.expr(b, join.On); err != nil {
				return err
			}
		}
	}
	if s.Where != nil {
		b.WriteString(" WHERE ")
		if err := c.expr(b, s.Where); err != nil {
			return err
		}
	}
	if len(s.GroupingSets) > 0 {
		b.WriteString(" GROUP BY GROUPING SETS (")
		for setIndex, set := range s.GroupingSets {
			if setIndex > 0 {
				b.WriteString(", ")
			}
			b.WriteString("(")
			for i, group := range set {
				if i > 0 {
					b.WriteString(", ")
				}
				if err := c.expr(b, group); err != nil {
					return err
				}
			}
			b.WriteString(")")
		}
		b.WriteString(")")
	} else if len(s.GroupBy) > 0 {
		b.WriteString(" GROUP BY ")
		for i, group := range s.GroupBy {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := c.expr(b, group); err != nil {
				return err
			}
		}
	}
	if s.Having != nil {
		b.WriteString(" HAVING ")
		if err := c.expr(b, s.Having); err != nil {
			return err
		}
	}
	if len(s.OrderBy) > 0 {
		b.WriteString(" ORDER BY ")
		if err := c.orderBy(b, s.OrderBy); err != nil {
			return err
		}
	}
	c.limitOffset(b, s.Limit, s.Offset)
	if s.ForUpdate && !strings.EqualFold(c.dialect.Name(), "sqlite") {
		b.WriteString(" FOR UPDATE")
		if len(s.ForUpdateOf) > 0 && strings.EqualFold(c.dialect.Name(), "postgres") {
			b.WriteString(" OF ")
			for i, table := range s.ForUpdateOf {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(c.quote(table))
			}
		}
		if s.ForUpdateNoWait {
			b.WriteString(" NOWAIT")
		} else if s.ForUpdateSkip {
			b.WriteString(" SKIP LOCKED")
		}
	}
	if s.Union != nil {
		if s.UnionAll {
			b.WriteString(" UNION ALL ")
		} else {
			b.WriteString(" UNION ")
		}
		if err := c.selectStmt(b, s.Union); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) setOpsStmt(b *strings.Builder, s *Select) error {
	order := s.OrderBy
	limit := s.Limit
	offset := s.Offset
	base := *s
	base.SetOps = nil
	base.OrderBy = nil
	base.Limit = nil
	base.Offset = 0
	b.WriteString("(")
	if err := c.selectStmt(b, &base); err != nil {
		return err
	}
	b.WriteString(")")
	for _, op := range s.SetOps {
		if op.Query == nil {
			continue
		}
		b.WriteString(" ")
		b.WriteString(string(op.Kind))
		if op.All {
			b.WriteString(" ALL")
		}
		b.WriteString(" (")
		if err := c.selectStmt(b, op.Query); err != nil {
			return err
		}
		b.WriteString(")")
	}
	if len(order) > 0 {
		b.WriteString(" ORDER BY ")
		unqualified := make([]Order, len(order))
		for i, term := range order {
			expr := term.Expr
			if column, ok := expr.(Column); ok && column.Table != "" {
				expr = Column{Name: column.Name}
			}
			term.Expr = expr
			unqualified[i] = term
		}
		if err := c.orderBy(b, unqualified); err != nil {
			return err
		}
	}
	c.limitOffset(b, limit, offset)
	return nil
}

func (c *compiler) insertStmt(b *strings.Builder, s *Insert) error {
	isMySQL := strings.EqualFold(c.dialect.Name(), "mysql")
	if isMySQL && s.Conflict != nil && len(s.Conflict.Update) == 0 {
		b.WriteString("INSERT IGNORE INTO ")
	} else {
		b.WriteString("INSERT INTO ")
	}
	c.table(b, s.Table)
	if len(s.Columns) > 0 {
		b.WriteString(" (")
		for i, column := range s.Columns {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(c.quote(column))
		}
		b.WriteString(")")
	}
	if len(s.Rows) == 0 {
		b.WriteString(" DEFAULT VALUES")
	} else {
		b.WriteString(" VALUES ")
		for i, row := range s.Rows {
			if i > 0 {
				b.WriteString(", ")
			}
			if len(row) != len(s.Columns) {
				return fmt.Errorf("query: insert row %d has %d values for %d columns", i, len(row), len(s.Columns))
			}
			b.WriteString("(")
			for j, value := range row {
				if j > 0 {
					b.WriteString(", ")
				}
				if err := c.expr(b, value); err != nil {
					return err
				}
			}
			b.WriteString(")")
		}
	}
	if err := c.conflict(b, s.Conflict); err != nil {
		return err
	}
	return c.returning(b, s.Returning)
}

func (c *compiler) conflict(b *strings.Builder, conflict *Conflict) error {
	if conflict == nil {
		return nil
	}
	if strings.EqualFold(c.dialect.Name(), "mysql") {
		for i, column := range conflict.Update {
			if i == 0 {
				b.WriteString(" ON DUPLICATE KEY UPDATE ")
			} else {
				b.WriteString(", ")
			}
			name := c.quote(column)
			b.WriteString(name + " = VALUES(" + name + ")")
		}
		return nil
	}
	b.WriteString(" ON CONFLICT")
	if len(conflict.Target) > 0 {
		b.WriteString(" (")
		c.identList(b, conflict.Target)
		b.WriteString(")")
	}
	if len(conflict.Update) == 0 {
		b.WriteString(" DO NOTHING")
		return nil
	}
	if len(conflict.Target) == 0 {
		return fmt.Errorf("query: ON CONFLICT DO UPDATE needs a target")
	}
	b.WriteString(" DO UPDATE SET ")
	for i, column := range conflict.Update {
		if i > 0 {
			b.WriteString(", ")
		}
		name := c.quote(column)
		b.WriteString(name + " = excluded." + name)
	}
	return nil
}

func (c *compiler) updateStmt(b *strings.Builder, s *Update) error {
	if len(s.Sets) == 0 {
		return fmt.Errorf("query: update without assignments")
	}
	b.WriteString("UPDATE ")
	c.table(b, s.Table)
	b.WriteString(" SET ")
	for i, set := range s.Sets {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c.quote(set.Column))
		b.WriteString(" = ")
		if err := c.expr(b, set.Value); err != nil {
			return err
		}
	}
	if s.Where != nil {
		b.WriteString(" WHERE ")
		if err := c.expr(b, s.Where); err != nil {
			return err
		}
	}
	return c.returning(b, s.Returning)
}

func (c *compiler) deleteStmt(b *strings.Builder, s *Delete) error {
	b.WriteString("DELETE FROM ")
	c.table(b, s.Table)
	if s.Where != nil {
		b.WriteString(" WHERE ")
		if err := c.expr(b, s.Where); err != nil {
			return err
		}
	}
	return c.returning(b, s.Returning)
}

func (c *compiler) returning(b *strings.Builder, columns []string) error {
	if len(columns) == 0 {
		return nil
	}
	if !c.dialect.SupportsReturning() {
		return fmt.Errorf("query: dialect %s does not support RETURNING", c.dialect.Name())
	}
	b.WriteString(" RETURNING ")
	for i, column := range columns {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c.quote(column))
	}
	return nil
}

func (c *compiler) createTableStmt(b *strings.Builder, s *CreateTable) error {
	if len(s.Columns) == 0 {
		return fmt.Errorf("query: create table without columns")
	}
	b.WriteString("CREATE TABLE ")
	if s.IfNotExists {
		b.WriteString("IF NOT EXISTS ")
	}
	b.WriteString(c.quote(s.Name))
	b.WriteString(" (")
	first := true
	for _, column := range s.Columns {
		if !first {
			b.WriteString(", ")
		}
		first = false
		if err := c.columnDef(b, column); err != nil {
			return err
		}
	}
	if len(s.PrimaryKey) > 0 {
		b.WriteString(", PRIMARY KEY (")
		c.identList(b, s.PrimaryKey)
		b.WriteString(")")
	}
	isMySQL := strings.EqualFold(c.dialect.Name(), "mysql")
	for _, unique := range s.Uniques {
		if isMySQL {
			b.WriteString(", UNIQUE KEY ")
			b.WriteString(c.quote(uniqueConstraintName(s.Name, unique)))
			b.WriteString(" (")
			c.identList(b, unique)
			b.WriteString(")")
		} else {
			b.WriteString(", UNIQUE (")
			c.identList(b, unique)
			b.WriteString(")")
		}
	}
	if isMySQL {
		// MySQL ignores inline column REFERENCES clauses; foreign keys must be
		// declared as table constraints to enforce ON DELETE behavior.
		for _, column := range s.Columns {
			if column.References == nil {
				continue
			}
			b.WriteString(", CONSTRAINT ")
			b.WriteString(c.quote(relationConstraintName(s.Name + "_" + column.Name + "_fkey")))
			b.WriteString(" FOREIGN KEY (")
			b.WriteString(c.quote(column.Name))
			b.WriteString(") REFERENCES ")
			b.WriteString(c.quote(column.References.Table))
			b.WriteString(" (")
			b.WriteString(c.quote(column.References.Column))
			b.WriteString(")")
			if action := NormalizeOnDelete(column.References.OnDelete); action != "" {
				b.WriteString(" ON DELETE ")
				b.WriteString(action)
			}
		}
	}
	b.WriteString(")")
	return nil
}

func (c *compiler) columnDef(b *strings.Builder, column ColumnDef) error {
	if column.Type == "" {
		return fmt.Errorf("query: column %q has no type", column.Name)
	}
	b.WriteString(c.quote(column.Name))
	b.WriteString(" ")
	b.WriteString(NormalizeColumnType(column.Type, column.References))
	if column.Generated != "" {
		b.WriteString(" GENERATED ALWAYS AS (" + column.Generated + ") STORED")
	}
	if column.AutoIncrement && strings.EqualFold(c.dialect.Name(), "mysql") {
		b.WriteString(" AUTO_INCREMENT")
	}
	if column.PrimaryKey {
		b.WriteString(" PRIMARY KEY")
	}
	if column.NotNull {
		b.WriteString(" NOT NULL")
	}
	if column.Unique {
		b.WriteString(" UNIQUE")
	}
	if column.Default != nil {
		b.WriteString(" DEFAULT ")
		if err := c.expr(b, column.Default); err != nil {
			return err
		}
	}
	if column.References != nil && !strings.EqualFold(c.dialect.Name(), "mysql") {
		b.WriteString(" REFERENCES ")
		b.WriteString(c.quote(column.References.Table))
		b.WriteString(" (")
		b.WriteString(c.quote(column.References.Column))
		b.WriteString(")")
		if action := NormalizeOnDelete(column.References.OnDelete); action != "" {
			b.WriteString(" ON DELETE ")
			b.WriteString(action)
		}
	}
	return nil
}

func (c *compiler) createIndexStmt(b *strings.Builder, s *CreateIndex) error {
	if len(s.Columns) == 0 && len(s.Expressions) == 0 {
		return fmt.Errorf("query: index without columns")
	}
	isMySQL := strings.EqualFold(c.dialect.Name(), "mysql")
	if isMySQL && s.Where != "" && s.Unique {
		// Indexing every row would reject rows the constraint allows.
		return fmt.Errorf("query: MySQL does not support conditional unique index %s", s.Name)
	}
	b.WriteString("CREATE ")
	if s.Unique {
		b.WriteString("UNIQUE ")
	}
	b.WriteString("INDEX ")
	if s.Concurrently {
		if !strings.EqualFold(c.dialect.Name(), "postgres") {
			return fmt.Errorf("query: CONCURRENTLY indexes are only supported on PostgreSQL")
		}
		b.WriteString("CONCURRENTLY ")
	}
	if s.IfNotExists {
		b.WriteString("IF NOT EXISTS ")
	}
	b.WriteString(c.quote(s.Name))
	b.WriteString(" ON ")
	b.WriteString(c.quote(s.Table))
	if s.Using != "" {
		if !validIndexMethod(s.Using) {
			return fmt.Errorf("query: invalid index method %q", s.Using)
		}
		b.WriteString(" USING ")
		b.WriteString(s.Using)
	}
	b.WriteString(" (")
	for i, column := range s.Columns {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c.quote(column))
		if i < len(s.OpClasses) && s.OpClasses[i] != "" {
			if !validIndexIdentifier(s.OpClasses[i]) {
				return fmt.Errorf("query: invalid operator class %q", s.OpClasses[i])
			}
			b.WriteString(" ")
			b.WriteString(s.OpClasses[i])
		}
		if slices.Contains(s.Descending, column) {
			b.WriteString(" DESC")
		}
	}
	for i, expression := range s.Expressions {
		if i > 0 {
			b.WriteString(", ")
		}
		c.indexExpression(b, expression)
	}
	b.WriteString(")")
	// MySQL has no partial indexes; a plain index is only a performance hint.
	if s.Where != "" && !isMySQL {
		b.WriteString(" WHERE ")
		b.WriteString(s.Where)
	}
	return nil
}

// indexExpression writes one expression key part. MySQL rejects a functional
// key part that is a bare column, so those stay plain columns.
func (c *compiler) indexExpression(b *strings.Builder, expression string) {
	text, direction := strings.TrimSpace(expression), ""
	for _, keyword := range []string{" ASC", " DESC"} {
		if len(text) > len(keyword) && strings.EqualFold(text[len(text)-len(keyword):], keyword) {
			text, direction = strings.TrimSpace(text[:len(text)-len(keyword)]), keyword
			break
		}
	}
	if validIndexIdentifier(text) {
		b.WriteString(c.quote(text))
	} else {
		b.WriteString("(" + text + ")")
	}
	b.WriteString(direction)
}

// RenameIdentifier renames a column inside a trusted SQL expression, leaving
// string literals and function names alone.
func RenameIdentifier(expression, from, to string) string {
	isWord := func(c byte) bool {
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	var out strings.Builder
	for i := 0; i < len(expression); {
		switch c := expression[i]; {
		case c == '\'' || c == '"' || c == '`':
			end := strings.IndexByte(expression[i+1:], c)
			if end < 0 {
				out.WriteString(expression[i:])
				return out.String()
			}
			text := expression[i : i+end+2]
			if c != '\'' && strings.EqualFold(text[1:len(text)-1], from) {
				text = string(c) + to + string(c)
			}
			out.WriteString(text)
			i += end + 2
		case isWord(c):
			end := i
			for end < len(expression) && isWord(expression[end]) {
				end++
			}
			word := expression[i:end]
			if strings.EqualFold(word, from) && !strings.HasPrefix(strings.TrimLeft(expression[end:], " "), "(") {
				word = to
			}
			out.WriteString(word)
			i = end
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}

func validIndexMethod(method string) bool {
	switch strings.ToLower(method) {
	case "btree", "hash", "gist", "gin", "spgist", "brin":
		return true
	}
	return false
}

func validIndexIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

func (c *compiler) identList(b *strings.Builder, names []string) {
	for i, name := range names {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(c.quote(name))
	}
}

func (c *compiler) expr(b *strings.Builder, expr Expr) error {
	switch e := expr.(type) {
	case Random:
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			b.WriteString("RAND()")
		} else {
			b.WriteString("RANDOM()")
		}
		return nil
	case OuterColumn:
		b.WriteString(c.quote(e.Name))
		return nil
	case Column:
		if e.Table != "" {
			b.WriteString(c.quote(e.Table))
			b.WriteString(".")
		}
		if e.Name == "*" {
			b.WriteString("*")
		} else {
			b.WriteString(c.quote(e.Name))
		}
		return nil
	case Value:
		b.WriteString(c.placeholder(e.V))
		return nil
	case Raw:
		b.WriteString(e.SQL)
		return nil
	case Star:
		if e.Table != "" {
			b.WriteString(c.quote(e.Table))
			b.WriteString(".")
		}
		b.WriteString("*")
		return nil
	case Func:
		// MySQL has no FILTER clause: the rows it excludes become NULL, which
		// aggregates ignore.
		if e.Filter != nil && len(e.Args) == 1 && strings.EqualFold(c.dialect.Name(), "mysql") {
			argument := e.Args[0]
			if _, star := argument.(Star); star {
				argument = Raw{SQL: "1"}
			}
			e.Args = []Expr{Case{Whens: []CaseWhen{{When: e.Filter, Then: argument}}}}
			e.Filter = nil
		}
		if strings.EqualFold(e.Name, "MODE") {
			if len(e.Args) != 1 {
				return fmt.Errorf("query: MODE needs an order expression")
			}
			b.WriteString("MODE() WITHIN GROUP (ORDER BY ")
			if err := c.expr(b, e.Args[0]); err != nil {
				return err
			}
			b.WriteString(")")
			return nil
		}
		if strings.EqualFold(e.Name, "PERCENTILE_CONT") || strings.EqualFold(e.Name, "PERCENTILE_DISC") {
			if len(e.Args) != 2 {
				return fmt.Errorf("query: %s needs a fraction and an order expression", e.Name)
			}
			b.WriteString(strings.ToUpper(e.Name))
			b.WriteString("(")
			if err := c.expr(b, e.Args[0]); err != nil {
				return err
			}
			b.WriteString(") WITHIN GROUP (ORDER BY ")
			if err := c.expr(b, e.Args[1]); err != nil {
				return err
			}
			b.WriteString(")")
			return nil
		}
		functionName := e.Name
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			switch strings.ToUpper(functionName) {
			case "ST_DWITHIN":
				if len(e.Args) != 3 {
					return fmt.Errorf("query: ST_DWithin needs 3 arguments")
				}
				b.WriteString("(ST_Distance(")
				if err := c.expr(b, e.Args[0]); err != nil {
					return err
				}
				b.WriteString(", ")
				if err := c.expr(b, e.Args[1]); err != nil {
					return err
				}
				b.WriteString(") <= ")
				if err := c.expr(b, e.Args[2]); err != nil {
					return err
				}
				b.WriteString(")")
				return nil
			case "ST_COVERS":
				functionName = "ST_Contains"
			case "ST_COVEREDBY":
				functionName = "ST_Within"
			}
		}
		b.WriteString(functionName)
		b.WriteString("(")
		if e.Distinct {
			b.WriteString("DISTINCT ")
		}
		for i, arg := range e.Args {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := c.expr(b, arg); err != nil {
				return err
			}
		}
		b.WriteString(")")
		if e.Filter != nil {
			b.WriteString(" FILTER (WHERE ")
			if err := c.expr(b, e.Filter); err != nil {
				return err
			}
			b.WriteString(")")
		}
		return nil
	case Bin:
		b.WriteString("(")
		if err := c.expr(b, e.Left); err != nil {
			return err
		}
		b.WriteString(" ")
		b.WriteString(e.Op)
		b.WriteString(" ")
		if err := c.expr(b, e.Right); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Not:
		b.WriteString("(NOT ")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case And:
		return c.logical(b, e.Exprs, " AND ")
	case Or:
		return c.logical(b, e.Exprs, " OR ")
	case Cmp:
		b.WriteString("(")
		if err := c.expr(b, e.Left); err != nil {
			return err
		}
		b.WriteString(" ")
		b.WriteString(e.Op)
		b.WriteString(" ")
		if err := c.expr(b, e.Right); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case IsNull:
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" IS NOT NULL)")
		} else {
			b.WriteString(" IS NULL)")
		}
		return nil
	case In:
		if len(e.Values) == 0 {
			if e.Not {
				b.WriteString("(1 = 1)")
			} else {
				b.WriteString("(1 = 0)")
			}
			return nil
		}
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" NOT IN (")
		} else {
			b.WriteString(" IN (")
		}
		for i, value := range e.Values {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := c.expr(b, value); err != nil {
				return err
			}
		}
		b.WriteString("))")
		return nil
	case Between:
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" NOT BETWEEN ")
		} else {
			b.WriteString(" BETWEEN ")
		}
		if err := c.expr(b, e.Low); err != nil {
			return err
		}
		b.WriteString(" AND ")
		if err := c.expr(b, e.High); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Like:
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" NOT")
		}
		b.WriteString(" ")
		b.WriteString(c.dialect.LikeOperator(e.Insensitive))
		b.WriteString(" ")
		if err := c.expr(b, e.Pattern); err != nil {
			return err
		}
		if e.Escape != "" {
			escape := strings.ReplaceAll(e.Escape, "'", "''")
			if strings.EqualFold(c.dialect.Name(), "mysql") {
				escape = strings.ReplaceAll(escape, "\\", "\\\\")
			}
			b.WriteString(" ESCAPE '")
			b.WriteString(escape)
			b.WriteString("'")
		}
		b.WriteString(")")
		return nil
	case Match:
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" NOT MATCH ")
		} else {
			b.WriteString(" MATCH ")
		}
		if err := c.expr(b, e.Query); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Extract:
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			// ISO weeks (mode 3) and the parts EXTRACT does not know.
			before, after := "", ""
			switch strings.ToUpper(e.Part) {
			case "DOW":
				before, after = "(DAYOFWEEK(", ") - 1)"
			case "DOY":
				before, after = "DAYOFYEAR(", ")"
			case "ISOYEAR":
				before, after = "(YEARWEEK(", ", 3) DIV 100)"
			case "WEEK":
				before, after = "WEEK(", ", 3)"
			}
			if before != "" {
				b.WriteString(before)
				if err := c.expr(b, e.Expr); err != nil {
					return err
				}
				b.WriteString(after)
				return nil
			}
		}
		b.WriteString("EXTRACT(")
		b.WriteString(e.Part)
		b.WriteString(" FROM ")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Cast:
		b.WriteString("CAST(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(" AS ")
		b.WriteString(e.Type)
		b.WriteString(")")
		return nil
	case JSONExtract:
		path := "$"
		for _, part := range e.Path {
			path += "." + part
		}
		if strings.EqualFold(c.dialect.Name(), "sqlite") {
			b.WriteString("json_extract(")
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			b.WriteString(", ")
			b.WriteString(c.placeholder(path))
			b.WriteString(")")
			return nil
		}
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			b.WriteString("JSON_UNQUOTE(JSON_EXTRACT(")
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			b.WriteString(", ")
			b.WriteString(c.placeholder(path))
			b.WriteString("))")
			return nil
		}
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(" #>> ARRAY[")
		for i, part := range e.Path {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(c.placeholder(part))
		}
		b.WriteString("]::text[])")
		return nil
	case ExistsSubquery:
		b.WriteString("EXISTS (")
		if err := c.selectStmt(b, e.Query); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case ScalarSubquery:
		b.WriteString("(")
		if err := c.selectStmt(b, e.Query); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Window:
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(" OVER (")
		if len(e.PartitionBy) > 0 {
			b.WriteString("PARTITION BY ")
			for i, part := range e.PartitionBy {
				if i > 0 {
					b.WriteString(", ")
				}
				if err := c.expr(b, part); err != nil {
					return err
				}
			}
		}
		if len(e.OrderBy) > 0 {
			if len(e.PartitionBy) > 0 {
				b.WriteString(" ")
			}
			b.WriteString("ORDER BY ")
			for i, order := range e.OrderBy {
				if i > 0 {
					b.WriteString(", ")
				}
				if err := c.expr(b, order.Expr); err != nil {
					return err
				}
				if order.Desc {
					b.WriteString(" DESC")
				} else {
					b.WriteString(" ASC")
				}
				if order.NullsFirst {
					b.WriteString(" NULLS FIRST")
				} else if order.NullsLast {
					b.WriteString(" NULLS LAST")
				}
			}
		}
		if e.Frame != "" {
			b.WriteString(" ")
			b.WriteString(e.Frame)
		}
		b.WriteString(")")
		return nil
	case DateAdd:
		signed := e.Amount
		if e.Subtract {
			signed = -signed
		}
		unit := strings.ToLower(strings.TrimSpace(e.Unit))
		switch unit {
		case "year", "month", "day", "hour", "minute", "second", "week":
		default:
			return fmt.Errorf("query: unsupported DateAdd unit %q", e.Unit)
		}
		if strings.EqualFold(c.dialect.Name(), "sqlite") {
			b.WriteString("datetime(")
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			if unit == "week" {
				signed *= 7
				unit = "day"
			}
			fmt.Fprintf(b, ", '%d %s')", signed, unit)
			return nil
		}
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			b.WriteString("DATE_ADD(")
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			fmt.Fprintf(b, ", INTERVAL %d %s)", signed, strings.ToUpper(unit))
			return nil
		}
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		fmt.Fprintf(b, " + INTERVAL '%d %s')", signed, unit)
		return nil
	case Trunc:
		if strings.EqualFold(c.dialect.Name(), "sqlite") {
			b.WriteString("strftime(")
			switch strings.ToLower(e.Part) {
			case "year":
				b.WriteString("'%Y-01-01', ")
			case "month":
				b.WriteString("'%Y-%m-01', ")
			case "day":
				b.WriteString("'%Y-%m-%d', ")
			case "hour":
				b.WriteString("'%Y-%m-%d %H:00:00', ")
			case "minute":
				b.WriteString("'%Y-%m-%d %H:%M:00', ")
			case "second":
				b.WriteString("'%Y-%m-%d %H:%M:%S', ")
			default:
				return fmt.Errorf("query: unsupported Trunc part %q", e.Part)
			}
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			b.WriteString(")")
			return nil
		}
		if strings.EqualFold(c.dialect.Name(), "mysql") {
			format := ""
			switch strings.ToLower(e.Part) {
			case "year":
				format = "%Y-01-01 00:00:00"
			case "month":
				format = "%Y-%m-01 00:00:00"
			case "day":
				format = "%Y-%m-%d 00:00:00"
			case "hour":
				format = "%Y-%m-%d %H:00:00"
			case "minute":
				format = "%Y-%m-%d %H:%i:00"
			case "second":
				format = "%Y-%m-%d %H:%i:%s"
			default:
				return fmt.Errorf("query: unsupported Trunc part %q", e.Part)
			}
			b.WriteString("CAST(DATE_FORMAT(")
			if err := c.expr(b, e.Expr); err != nil {
				return err
			}
			b.WriteString(", ")
			b.WriteString(c.placeholder(format))
			b.WriteString(") AS DATETIME)")
			return nil
		}
		b.WriteString("DATE_TRUNC('")
		b.WriteString(strings.ToLower(e.Part))
		b.WriteString("', ")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case Case:
		b.WriteString("CASE")
		for _, when := range e.Whens {
			b.WriteString(" WHEN ")
			if err := c.expr(b, when.When); err != nil {
				return err
			}
			b.WriteString(" THEN ")
			if err := c.expr(b, when.Then); err != nil {
				return err
			}
		}
		if e.Else != nil {
			b.WriteString(" ELSE ")
			if err := c.expr(b, e.Else); err != nil {
				return err
			}
		}
		b.WriteString(" END")
		return nil
	case InSubquery:
		b.WriteString("(")
		if err := c.expr(b, e.Expr); err != nil {
			return err
		}
		if e.Not {
			b.WriteString(" NOT IN (")
		} else {
			b.WriteString(" IN (")
		}
		if err := c.selectStmt(b, e.Query); err != nil {
			return err
		}
		b.WriteString("))")
		return nil
	default:
		return fmt.Errorf("query: unsupported expression %T", expr)
	}
}

func (c *compiler) logical(b *strings.Builder, exprs []Expr, operator string) error {
	if len(exprs) == 0 {
		return fmt.Errorf("query: empty logical expression")
	}
	b.WriteString("(")
	for i, expr := range exprs {
		if i > 0 {
			b.WriteString(operator)
		}
		if err := c.expr(b, expr); err != nil {
			return err
		}
	}
	b.WriteString(")")
	return nil
}

// limitOffset writes LIMIT/OFFSET. MySQL and SQLite accept OFFSET only after
// a LIMIT, so an offset on its own gets an unbounded one.
func (c *compiler) limitOffset(b *strings.Builder, limit *int64, offset int64) {
	if limit != nil {
		b.WriteString(" LIMIT ")
		b.WriteString(strconv.FormatInt(*limit, 10))
	} else if offset > 0 {
		switch strings.ToLower(c.dialect.Name()) {
		case "mysql", "mariadb":
			b.WriteString(" LIMIT 18446744073709551615")
		case "sqlite":
			b.WriteString(" LIMIT -1")
		}
	}
	if offset > 0 {
		b.WriteString(" OFFSET ")
		b.WriteString(strconv.FormatInt(offset, 10))
	}
}

func relationConstraintName(name string) string {
	if len(name) <= 63 {
		return name
	}
	return name[:63]
}

func uniqueConstraintName(table string, columns []string) string {
	return relationConstraintName(table + "_" + strings.Join(columns, "_") + "_key")
}
