package sqlite

import (
	"fmt"
	"strconv"
	"strings"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokNumber
	tokString
	tokBlob
	tokParam
	tokPunct
)

type token struct {
	kind   tokenKind
	text   string
	number float64
	blob   []byte
	param  int // -1 for ?, 1-based for $n
}

func lexSQL(sql string) ([]token, error) {
	var tokens []token
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
			continue
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("%w: unterminated comment", ErrInvalidFormat)
			}
			i += 2 + end + 2
			continue
		}
		switch c {
		case '\'':
			var builder strings.Builder
			i++
			closed := false
			for i < len(sql) {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						builder.WriteByte('\'')
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				builder.WriteByte(sql[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unterminated string", ErrInvalidFormat)
			}
			tokens = append(tokens, token{kind: tokString, text: builder.String()})
		case '"', '`':
			quote := c
			var builder strings.Builder
			i++
			closed := false
			for i < len(sql) {
				if sql[i] == quote {
					if i+1 < len(sql) && sql[i+1] == quote {
						builder.WriteByte(quote)
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				builder.WriteByte(sql[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unterminated identifier", ErrInvalidFormat)
			}
			tokens = append(tokens, token{kind: tokIdent, text: builder.String()})
		case '[':
			end := strings.IndexByte(sql[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("%w: unterminated identifier", ErrInvalidFormat)
			}
			tokens = append(tokens, token{kind: tokIdent, text: sql[i+1 : i+end]})
			i += end + 1
		case '?':
			tokens = append(tokens, token{kind: tokParam, param: -1})
			i++
		case '$':
			start := i + 1
			j := start
			for j < len(sql) && sql[j] >= '0' && sql[j] <= '9' {
				j++
			}
			if j == start {
				return nil, fmt.Errorf("%w: invalid placeholder", ErrInvalidFormat)
			}
			n, _ := strconv.Atoi(sql[start:j])
			tokens = append(tokens, token{kind: tokParam, param: n})
			i = j
		default:
			if c >= '0' && c <= '9' ||
				(c == '.' && i+1 < len(sql) && sql[i+1] >= '0' && sql[i+1] <= '9') {
				start := i
				for i < len(sql) && (sql[i] >= '0' && sql[i] <= '9' || sql[i] == '.') {
					i++
				}
				if i < len(sql) && (sql[i] == 'e' || sql[i] == 'E') {
					i++
					if i < len(sql) && (sql[i] == '+' || sql[i] == '-') {
						i++
					}
					for i < len(sql) && sql[i] >= '0' && sql[i] <= '9' {
						i++
					}
				}
				text := sql[start:i]
				number, err := strconv.ParseFloat(text, 64)
				if err != nil {
					return nil, fmt.Errorf("%w: invalid number %q", ErrInvalidFormat, text)
				}
				tokens = append(tokens, token{kind: tokNumber, text: text, number: number})
				continue
			}
			if isIdentStart(c) {
				start := i
				for i < len(sql) && isIdentPart(sql[i]) {
					i++
				}
				word := sql[start:i]
				if (word == "x" || word == "X") && i < len(sql) && sql[i] == '\'' {
					i++
					hexStart := i
					for i < len(sql) && sql[i] != '\'' {
						i++
					}
					if i >= len(sql) {
						return nil, fmt.Errorf("%w: unterminated blob", ErrInvalidFormat)
					}
					hexText := sql[hexStart:i]
					i++
					blob := make([]byte, len(hexText)/2)
					for k := 0; k < len(blob); k++ {
						hi, ok1 := hexDigit(hexText[2*k])
						lo, ok2 := hexDigit(hexText[2*k+1])
						if !ok1 || !ok2 {
							return nil, fmt.Errorf("%w: invalid blob literal", ErrInvalidFormat)
						}
						blob[k] = hi<<4 | lo
					}
					tokens = append(tokens, token{kind: tokBlob, blob: blob})
					continue
				}
				tokens = append(tokens, token{kind: tokIdent, text: word})
				continue
			}
			// Punctuation, longest match first.
			two := ""
			if i+1 < len(sql) {
				two = sql[i : i+2]
			}
			switch two {
			case "<=", ">=", "<>", "!=", "||":
				tokens = append(tokens, token{kind: tokPunct, text: two})
				i += 2
				continue
			}
			if strings.ContainsRune("(),;.=<>!+-*/%", rune(c)) {
				tokens = append(tokens, token{kind: tokPunct, text: string(c)})
				i++
				continue
			}
			return nil, fmt.Errorf("%w: unexpected character %q", ErrInvalidFormat, c)
		}
	}
	tokens = append(tokens, token{kind: tokEOF})
	return tokens, nil
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9' || c == '$'
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// ---- AST ----

type sqlExpr interface{}

type literalExpr struct{ value any }
type paramExpr struct{ index int }
type columnExpr struct {
	table string
	name  string
}
type starExpr struct{ table string }
type funcExpr struct {
	name     string
	args     []sqlExpr
	distinct bool
}
type subqueryExpr struct{ stmt *selectStmt }
type existsExpr struct{ stmt *selectStmt }
type inSubqueryExpr struct {
	expr  sqlExpr
	query *selectStmt
	not   bool
}
type cteStmt struct {
	name    string
	columns []string
	query   *selectStmt
}
type binaryExpr struct {
	op    string
	left  sqlExpr
	right sqlExpr
}
type notExpr struct{ expr sqlExpr }
type isNullExpr struct {
	expr sqlExpr
	not  bool
}
type inExpr struct {
	expr sqlExpr
	list []sqlExpr
	not  bool
}
type betweenExpr struct {
	expr sqlExpr
	low  sqlExpr
	high sqlExpr
	not  bool
}
type likeExpr struct {
	expr    sqlExpr
	pattern sqlExpr
	not     bool
}

type matchExpr struct {
	expr  sqlExpr
	query sqlExpr
	not   bool
}

type conflictClause struct {
	target []string
	sets   []conflictSet // empty means DO NOTHING
}

type conflictSet struct{ column, source string }

type setItem struct {
	column string
	value  sqlExpr
}

type createTableStmt struct {
	name         string
	columns      []Column
	primaryKey   []string
	uniques      [][]string
	checks       []string
	ifNotExists  bool
	withoutRowID bool
	virtual      bool
	module       string
	ftsOptions   map[string]string
}

type dropTableStmt struct {
	name     string
	ifExists bool
}

type insertStmt struct {
	conflict  *conflictClause
	table     string
	columns   []string
	tuples    [][]sqlExpr
	returning []string
}

type updateStmt struct {
	table string
	sets  []setItem
	where sqlExpr
}

type deleteStmt struct {
	table string
	where sqlExpr
}

type createIndexStmt struct {
	name    string
	table   string
	columns []string
	// expressions marks a column list to be read from the statement text.
	expressions bool
	unique      bool
	ifNotExists bool
	partial     bool
}

type dropIndexStmt struct {
	name     string
	ifExists bool
}

type selectColumnStmt struct {
	expr  sqlExpr
	alias string
}

type selectOrderStmt struct {
	expr       sqlExpr
	desc       bool
	nullsFirst bool
	nullsLast  bool
}

type selectJoinStmt struct {
	kind  string
	table string
	alias string
	query *selectStmt
	on    sqlExpr
}

type selectStmt struct {
	distinct  bool
	columns   []selectColumnStmt
	ctes      []cteStmt
	from      string
	fromQuery *selectStmt
	alias     string
	joins     []selectJoinStmt
	where     sqlExpr
	groupBy   []sqlExpr
	having    sqlExpr
	orderBy   []selectOrderStmt
	limit     *int64
	offset    int64
	union     *selectStmt
	unionAll  bool
	recursive bool
}

// ---- parser ----

type sqlParser struct {
	tokens    []token
	pos       int
	nextParam int
	args      []any
}

func parseSQL(sql string) (any, error) {
	tokens, err := lexSQL(sql)
	if err != nil {
		return nil, err
	}
	parser := &sqlParser{tokens: tokens}
	statement, err := parser.statement()
	if err != nil {
		return nil, err
	}
	for parser.isPunct(";") {
		parser.advance()
	}
	if parser.current().kind != tokEOF {
		return nil, fmt.Errorf("%w: unexpected token %q", ErrInvalidFormat, parser.current().text)
	}
	return statement, nil
}

func parseExpressionSQL(text string) (sqlExpr, error) {
	tokens, err := lexSQL(text)
	if err != nil {
		return nil, err
	}
	parser := &sqlParser{tokens: tokens}
	expr, err := parser.expression()
	if err != nil {
		return nil, err
	}
	if parser.current().kind != tokEOF {
		return nil, fmt.Errorf("%w: unexpected token %q", ErrInvalidFormat, parser.current().text)
	}
	return expr, nil
}

func (p *sqlParser) current() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *sqlParser) advance() token {
	tok := p.current()
	p.pos++
	return tok
}

func (p *sqlParser) isKeyword(word string) bool {
	tok := p.current()
	return tok.kind == tokIdent && strings.EqualFold(tok.text, word)
}

func (p *sqlParser) acceptKeyword(word string) bool {
	if p.isKeyword(word) {
		p.advance()
		return true
	}
	return false
}

func (p *sqlParser) expectKeyword(word string) error {
	if !p.acceptKeyword(word) {
		return fmt.Errorf("%w: expected %s, got %q", ErrInvalidFormat, word, p.current().text)
	}
	return nil
}

func (p *sqlParser) isPunct(s string) bool {
	tok := p.current()
	return tok.kind == tokPunct && tok.text == s
}

func (p *sqlParser) acceptPunct(s string) bool {
	if p.isPunct(s) {
		p.advance()
		return true
	}
	return false
}

func (p *sqlParser) expectPunct(s string) error {
	if !p.acceptPunct(s) {
		return fmt.Errorf("%w: expected %q, got %q", ErrInvalidFormat, s, p.current().text)
	}
	return nil
}

func (p *sqlParser) identifier() (string, error) {
	tok := p.current()
	if tok.kind != tokIdent {
		return "", fmt.Errorf("%w: expected identifier, got %q", ErrInvalidFormat, tok.text)
	}
	p.advance()
	return tok.text, nil
}

func (p *sqlParser) statement() (any, error) {
	switch {
	case p.acceptKeyword("CREATE"):
		p.acceptKeyword("TEMP")
		p.acceptKeyword("TEMPORARY")
		if p.acceptKeyword("UNIQUE") {
			if err := p.expectKeyword("INDEX"); err != nil {
				return nil, err
			}
			return p.createIndex(true)
		}
		if p.acceptKeyword("INDEX") {
			return p.createIndex(false)
		}
		if p.acceptKeyword("VIRTUAL") {
			if err := p.expectKeyword("TABLE"); err != nil {
				return nil, err
			}
			return p.createVirtualTable()
		}
		if err := p.expectKeyword("TABLE"); err != nil {
			return nil, err
		}
		return p.createTable()
	case p.acceptKeyword("DROP"):
		if p.acceptKeyword("INDEX") {
			return p.dropIndex()
		}
		if err := p.expectKeyword("TABLE"); err != nil {
			return nil, err
		}
		return p.dropTable()
	case p.acceptKeyword("INSERT"):
		return p.insert()
	case p.acceptKeyword("UPDATE"):
		return p.update()
	case p.acceptKeyword("DELETE"):
		return p.delete()
	case p.isKeyword("SELECT"):
		return p.selectStatement()
	case p.acceptKeyword("SAVEPOINT"):
		return p.savepointStatement("savepoint")
	case p.acceptKeyword("RELEASE"):
		return p.savepointStatement("release")
	case p.acceptKeyword("ROLLBACK"):
		return p.savepointStatement("rollback")
	default:
		return nil, fmt.Errorf("%w: statement %q", ErrNotSupported, p.current().text)
	}
}

var constraintKeywords = map[string]bool{
	"PRIMARY": true, "NOT": true, "UNIQUE": true, "CHECK": true,
	"DEFAULT": true, "COLLATE": true, "REFERENCES": true,
	"GENERATED": true, "CONSTRAINT": true, "AUTOINCREMENT": true,
	"AS": true,
}

func (p *sqlParser) createTable() (any, error) {
	statement := &createTableStmt{}
	if p.acceptKeyword("IF") {
		if err := p.expectKeyword("NOT"); err != nil {
			return nil, err
		}
		if err := p.expectKeyword("EXISTS"); err != nil {
			return nil, err
		}
		statement.ifNotExists = true
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.name = name
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	for {
		for p.acceptPunct(",") {
		}
		if p.isPunct(")") {
			break
		}
		tok := p.current()
		if tok.kind == tokIdent && strings.EqualFold(tok.text, "UNIQUE") {
			p.advance()
			if err := p.expectPunct("("); err != nil {
				return nil, err
			}
			var group []string
			for {
				name, err := p.identifier()
				if err != nil {
					return nil, err
				}
				group = append(group, name)
				if !p.acceptPunct(",") {
					break
				}
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			statement.uniques = append(statement.uniques, group)
			continue
		}
		if tok.kind == tokIdent && strings.EqualFold(tok.text, "PRIMARY") {
			p.advance()
			if err := p.expectKeyword("KEY"); err != nil {
				return nil, err
			}
			if err := p.expectPunct("("); err != nil {
				return nil, err
			}
			for {
				name, err := p.identifier()
				if err != nil {
					return nil, err
				}
				statement.primaryKey = append(statement.primaryKey, name)
				if !p.acceptPunct(",") {
					break
				}
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			continue
		}
		if tok.kind == tokIdent && (constraintKeywords[strings.ToUpper(tok.text)] || strings.EqualFold(tok.text, "FOREIGN")) {
			constraintTokens := p.collectUntilColumnEnd()
			definition := strings.TrimSpace(tokensText(constraintTokens))
			upper := asciiUpper(definition)
			if isKeptTableConstraint(upper) {
				statement.checks = append(statement.checks, definition)
			}
			continue
		}
		columnName, err := p.identifier()
		if err != nil {
			return nil, err
		}
		column := Column{Name: columnName}
		var typeParts []string
		typeDepth := 0
		for {
			tok := p.current()
			if tok.kind == tokPunct {
				switch tok.text {
				case "(":
					typeDepth++
				case ")":
					if typeDepth == 0 {
						goto constraints
					}
					typeDepth--
				case ",":
					if typeDepth == 0 {
						goto constraints
					}
				}
			}
			if tok.kind == tokIdent && typeDepth == 0 && constraintKeywords[strings.ToUpper(tok.text)] {
				break
			}
			if tok.kind == tokEOF {
				return nil, fmt.Errorf("%w: unterminated column definition", ErrInvalidFormat)
			}
			typeParts = append(typeParts, p.typeTokenText(p.advance()))
		}
	constraints:
		column.DeclType = joinTypeParts(typeParts)
		// Collect the constraints to detect PRIMARY KEY and REFERENCES.
		var constraints []string
		var constraintTokens []token
		constraintDepth := 0
		for {
			tok := p.current()
			if tok.kind == tokPunct {
				switch tok.text {
				case "(":
					constraintDepth++
				case ")":
					if constraintDepth == 0 {
						goto endColumn
					}
					constraintDepth--
				case ",":
					if constraintDepth == 0 {
						goto endColumn
					}
				}
			}
			if tok.kind == tokEOF {
				return nil, fmt.Errorf("%w: unterminated constraint", ErrInvalidFormat)
			}
			constraintTokens = append(constraintTokens, tok)
			if tok.kind == tokIdent {
				constraints = append(constraints, strings.ToUpper(tok.text))
			}
			p.advance()
		}
	endColumn:
		if containsSequence(constraints, "PRIMARY", "KEY") {
			column.PrimaryKey = true
		}
		column.References = referenceFromTokens(constraintTokens)
		constraintText := tokensText(constraintTokens)
		column.NotNull, column.Unique, column.DefaultSQL = columnOptions(withoutGenerated(constraintText))
		column.GeneratedSQL = columnGenerated(constraintText)
		column.Checks = columnChecks(constraintText)
		statement.columns = append(statement.columns, column)
	}
	if err := p.expectPunct(")"); err != nil {
		return nil, err
	}
	if p.acceptKeyword("WITHOUT") {
		if err := p.expectKeyword("ROWID"); err != nil {
			return nil, err
		}
		statement.withoutRowID = true
	}
	if len(statement.columns) == 0 {
		return nil, fmt.Errorf("%w: table without columns", ErrInvalidFormat)
	}
	return statement, nil
}

// createVirtualTable parses CREATE VIRTUAL TABLE name USING fts5(cols...).
func (p *sqlParser) createVirtualTable() (any, error) {
	statement := &createTableStmt{virtual: true, ftsOptions: make(map[string]string)}
	if p.acceptKeyword("IF") {
		if err := p.expectKeyword("NOT"); err != nil {
			return nil, err
		}
		if err := p.expectKeyword("EXISTS"); err != nil {
			return nil, err
		}
		statement.ifNotExists = true
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.name = name
	if err := p.expectKeyword("USING"); err != nil {
		return nil, err
	}
	module, err := p.identifier()
	if err != nil {
		return nil, err
	}
	module = strings.ToLower(module)
	if module != "fts5" {
		return nil, fmt.Errorf("%w: virtual table module %q", ErrNotSupported, module)
	}
	statement.module = module
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	for {
		if p.isPunct(")") {
			p.advance()
			break
		}
		if p.current().kind == tokEOF {
			return nil, fmt.Errorf("%w: unterminated virtual table definition", ErrInvalidFormat)
		}
		if p.acceptPunct(",") {
			continue
		}
		tok := p.current()
		if tok.kind == tokIdent && p.peekPunct("=") {
			key := strings.ToLower(tok.text)
			p.advance()
			p.advance() // '='
			var value strings.Builder
			depth := 0
			for {
				if p.current().kind == tokEOF {
					return nil, fmt.Errorf("%w: unterminated virtual table option", ErrInvalidFormat)
				}
				if depth == 0 && (p.isPunct(",") || p.isPunct(")")) {
					break
				}
				part := p.advance()
				if part.kind == tokPunct && part.text == "(" {
					depth++
				} else if part.kind == tokPunct && part.text == ")" {
					if depth == 0 {
						break
					}
					depth--
				}
				if value.Len() > 0 {
					value.WriteByte(' ')
				}
				value.WriteString(part.text)
			}
			statement.ftsOptions[key] = strings.TrimSpace(value.String())
			continue
		}
		if tok.kind != tokIdent && tok.kind != tokString {
			return nil, fmt.Errorf("%w: fts5 column name %q", ErrInvalidFormat, tok.text)
		}
		p.advance()
		statement.columns = append(statement.columns, Column{Name: tok.text})
		// UNINDEXED is a per-column modifier in fts5 definitions.
		if p.isKeyword("UNINDEXED") {
			p.advance()
		}
	}
	if len(statement.columns) == 0 {
		return nil, fmt.Errorf("%w: fts5 table without columns", ErrInvalidFormat)
	}
	return statement, nil
}
func (p *sqlParser) peekPunct(text string) bool {
	if p.pos+1 >= len(p.tokens) {
		return false
	}
	tok := p.tokens[p.pos+1]
	return tok.kind == tokPunct && tok.text == text
}

func (p *sqlParser) peekKeyword(word string) bool {
	if p.pos+1 >= len(p.tokens) {
		return false
	}
	tok := p.tokens[p.pos+1]
	return tok.kind == tokIdent && strings.EqualFold(tok.text, word)
}

func (p *sqlParser) typeTokenText(tok token) string {
	switch tok.kind {
	case tokNumber:
		return tok.text
	case tokString:
		return tok.text
	case tokIdent, tokPunct:
		return tok.text
	}
	return ""
}

func joinTypeParts(parts []string) string {
	var builder strings.Builder
	for i, part := range parts {
		switch part {
		case "(", ")", ",":
			builder.WriteString(part)
		default:
			if i > 0 && !strings.HasSuffix(builder.String(), "(") {
				builder.WriteByte(' ')
			}
			builder.WriteString(part)
		}
	}
	return strings.TrimSpace(builder.String())
}

func containsSequence(values []string, sequence ...string) bool {
	for i := 0; i+len(sequence) <= len(values); i++ {
		matched := true
		for j, want := range sequence {
			if values[i+j] != want {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func (p *sqlParser) collectUntilColumnEnd() []token {
	var tokens []token
	depth := 0
	for {
		tok := p.current()
		if tok.kind == tokEOF {
			return tokens
		}
		if tok.kind == tokPunct {
			switch tok.text {
			case "(":
				depth++
			case ")":
				if depth == 0 {
					return tokens
				}
				depth--
			case ",":
				if depth == 0 {
					return tokens
				}
			}
		}
		tokens = append(tokens, tok)
		p.advance()
	}
}

func (p *sqlParser) dropTable() (any, error) {
	statement := &dropTableStmt{}
	if p.acceptKeyword("IF") {
		if err := p.expectKeyword("EXISTS"); err != nil {
			return nil, err
		}
		statement.ifExists = true
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.name = name
	return statement, nil
}

func (p *sqlParser) insert() (any, error) {
	if err := p.expectKeyword("INTO"); err != nil {
		return nil, err
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement := &insertStmt{table: name}
	if p.acceptPunct("(") {
		for {
			column, err := p.identifier()
			if err != nil {
				return nil, err
			}
			statement.columns = append(statement.columns, column)
			if p.acceptPunct(")") {
				break
			}
			if err := p.expectPunct(","); err != nil {
				return nil, err
			}
		}
	}
	if err := p.expectKeyword("VALUES"); err != nil {
		return nil, err
	}
	for {
		if err := p.expectPunct("("); err != nil {
			return nil, err
		}
		var tuple []sqlExpr
		for {
			value, err := p.expression()
			if err != nil {
				return nil, err
			}
			tuple = append(tuple, value)
			if p.acceptPunct(")") {
				break
			}
			if err := p.expectPunct(","); err != nil {
				return nil, err
			}
		}
		statement.tuples = append(statement.tuples, tuple)
		if !p.acceptPunct(",") {
			break
		}
	}
	if p.acceptKeyword("ON") {
		conflict, err := p.conflictClause()
		if err != nil {
			return nil, err
		}
		statement.conflict = conflict
	}
	if p.acceptKeyword("RETURNING") {
		for {
			column, err := p.identifier()
			if err != nil {
				return nil, err
			}
			statement.returning = append(statement.returning, column)
			if !p.acceptPunct(",") {
				break
			}
		}
	}
	return statement, nil
}

// conflictClause parses the part after ON of
// "ON CONFLICT [(columns)] DO NOTHING | DO UPDATE SET c = excluded.c, ...".
func (p *sqlParser) conflictClause() (*conflictClause, error) {
	if err := p.expectKeyword("CONFLICT"); err != nil {
		return nil, err
	}
	clause := &conflictClause{}
	if p.acceptPunct("(") {
		for {
			column, err := p.identifier()
			if err != nil {
				return nil, err
			}
			clause.target = append(clause.target, column)
			if p.acceptPunct(")") {
				break
			}
			if err := p.expectPunct(","); err != nil {
				return nil, err
			}
		}
	}
	if err := p.expectKeyword("DO"); err != nil {
		return nil, err
	}
	if p.acceptKeyword("NOTHING") {
		return clause, nil
	}
	if err := p.expectKeyword("UPDATE"); err != nil {
		return nil, err
	}
	if err := p.expectKeyword("SET"); err != nil {
		return nil, err
	}
	if len(clause.target) == 0 {
		return nil, fmt.Errorf("sqlite: DO UPDATE needs a conflict target")
	}
	for {
		column, err := p.identifier()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct("="); err != nil {
			return nil, err
		}
		// Only "column = excluded.column" is supported.
		if err := p.expectKeyword("excluded"); err != nil {
			return nil, err
		}
		if err := p.expectPunct("."); err != nil {
			return nil, err
		}
		source, err := p.identifier()
		if err != nil {
			return nil, err
		}
		clause.sets = append(clause.sets, conflictSet{column: column, source: source})
		if !p.acceptPunct(",") {
			return clause, nil
		}
	}
}

func (p *sqlParser) update() (any, error) {
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement := &updateStmt{table: name}
	if err := p.expectKeyword("SET"); err != nil {
		return nil, err
	}
	for {
		column, err := p.identifier()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct("="); err != nil {
			return nil, err
		}
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		statement.sets = append(statement.sets, setItem{column: column, value: value})
		if !p.acceptPunct(",") {
			break
		}
	}
	if p.acceptKeyword("WHERE") {
		statement.where, err = p.expression()
		if err != nil {
			return nil, err
		}
	}
	return statement, nil
}

func (p *sqlParser) delete() (any, error) {
	if err := p.expectKeyword("FROM"); err != nil {
		return nil, err
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement := &deleteStmt{table: name}
	if p.acceptKeyword("WHERE") {
		statement.where, err = p.expression()
		if err != nil {
			return nil, err
		}
	}
	return statement, nil
}

// ---- expressions ----

func (p *sqlParser) expression() (sqlExpr, error) {
	return p.orExpr()
}

func (p *sqlParser) orExpr() (sqlExpr, error) {
	left, err := p.andExpr()
	if err != nil {
		return nil, err
	}
	for p.acceptKeyword("OR") {
		right, err := p.andExpr()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: "OR", left: left, right: right}
	}
	return left, nil
}

func (p *sqlParser) andExpr() (sqlExpr, error) {
	left, err := p.notExpr()
	if err != nil {
		return nil, err
	}
	for p.acceptKeyword("AND") {
		right, err := p.notExpr()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: "AND", left: left, right: right}
	}
	return left, nil
}

func (p *sqlParser) notExpr() (sqlExpr, error) {
	if p.acceptKeyword("NOT") {
		value, err := p.notExpr()
		if err != nil {
			return nil, err
		}
		return notExpr{expr: value}, nil
	}
	return p.predicate()
}

func (p *sqlParser) sumExpr() (sqlExpr, error) {
	left, err := p.productExpr()
	if err != nil {
		return nil, err
	}
	for p.isPunct("+") || p.isPunct("-") {
		op := p.advance().text
		right, err := p.productExpr()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *sqlParser) productExpr() (sqlExpr, error) {
	left, err := p.concatExpr()
	if err != nil {
		return nil, err
	}
	for p.isPunct("*") || p.isPunct("/") || p.isPunct("%") {
		op := p.advance().text
		right, err := p.concatExpr()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

// concatExpr parses ||, which binds tighter than arithmetic as in SQLite.
func (p *sqlParser) concatExpr() (sqlExpr, error) {
	left, err := p.primary()
	if err != nil {
		return nil, err
	}
	for p.isPunct("||") {
		p.advance()
		right, err := p.primary()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: "||", left: left, right: right}
	}
	return left, nil
}

func (p *sqlParser) predicate() (sqlExpr, error) {
	left, err := p.sumExpr()
	if err != nil {
		return nil, err
	}
	for {
		switch {
		case p.acceptKeyword("IS"):
			not := p.acceptKeyword("NOT")
			if err := p.expectKeyword("NULL"); err != nil {
				return nil, err
			}
			left = isNullExpr{expr: left, not: not}
		case p.acceptKeyword("IN"):
			if p.isPunct("(") && p.peekSelect() {
				p.advance()
				query, err := p.nestedSelect()
				if err != nil {
					return nil, err
				}
				if err := p.expectPunct(")"); err != nil {
					return nil, err
				}
				left = inSubqueryExpr{expr: left, query: query}
			} else {
				list, err := p.expressionList()
				if err != nil {
					return nil, err
				}
				left = inExpr{expr: left, list: list}
			}
		case p.acceptKeyword("MATCH"):
			right, err := p.sumExpr()
			if err != nil {
				return nil, err
			}
			left = matchExpr{expr: left, query: right}
		case p.isKeyword("NOT") && p.peekKeyword("MATCH"):
			p.advance()
			p.advance()
			right, err := p.sumExpr()
			if err != nil {
				return nil, err
			}
			left = matchExpr{expr: left, query: right, not: true}
		case p.acceptKeyword("BETWEEN"):
			low, err := p.sumExpr()
			if err != nil {
				return nil, err
			}
			if err := p.expectKeyword("AND"); err != nil {
				return nil, err
			}
			high, err := p.sumExpr()
			if err != nil {
				return nil, err
			}
			left = betweenExpr{expr: left, low: low, high: high}
		case p.acceptKeyword("LIKE"):
			pattern, err := p.sumExpr()
			if err != nil {
				return nil, err
			}
			left = likeExpr{expr: left, pattern: pattern}
		case p.acceptKeyword("NOT"):
			switch {
			case p.acceptKeyword("IN"):
				if p.isPunct("(") && p.peekSelect() {
					p.advance()
					query, err := p.nestedSelect()
					if err != nil {
						return nil, err
					}
					if err := p.expectPunct(")"); err != nil {
						return nil, err
					}
					left = inSubqueryExpr{expr: left, query: query, not: true}
				} else {
					list, err := p.expressionList()
					if err != nil {
						return nil, err
					}
					left = inExpr{expr: left, list: list, not: true}
				}
			case p.acceptKeyword("BETWEEN"):
				low, err := p.sumExpr()
				if err != nil {
					return nil, err
				}
				if err := p.expectKeyword("AND"); err != nil {
					return nil, err
				}
				high, err := p.sumExpr()
				if err != nil {
					return nil, err
				}
				left = betweenExpr{expr: left, low: low, high: high, not: true}
			case p.acceptKeyword("LIKE"):
				pattern, err := p.sumExpr()
				if err != nil {
					return nil, err
				}
				left = likeExpr{expr: left, pattern: pattern, not: true}
			default:
				return nil, fmt.Errorf("%w: expected IN, BETWEEN or LIKE after NOT", ErrInvalidFormat)
			}
		default:
			tok := p.current()
			if tok.kind == tokPunct {
				switch tok.text {
				case "=", "<", "<=", ">", ">=", "<>", "!=":
					p.advance()
					right, err := p.sumExpr()
					if err != nil {
						return nil, err
					}
					left = binaryExpr{op: tok.text, left: left, right: right}
					continue
				}
			}
			return left, nil
		}
	}
}

func (p *sqlParser) expressionList() ([]sqlExpr, error) {
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	var list []sqlExpr
	for {
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		list = append(list, value)
		if p.acceptPunct(")") {
			break
		}
		if err := p.expectPunct(","); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (p *sqlParser) primary() (sqlExpr, error) {
	if p.isKeyword("EXISTS") {
		start := p.pos
		p.advance()
		if p.isPunct("(") && p.peekSelect() {
			p.advance()
			query, err := p.nestedSelect()
			if err != nil {
				return nil, err
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			return existsExpr{stmt: query}, nil
		}
		p.pos = start
	}
	tok := p.current()
	switch tok.kind {
	case tokNumber:
		p.advance()
		if strings.ContainsAny(tok.text, ".eE") {
			return literalExpr{value: tok.number}, nil
		}
		value, err := strconv.ParseInt(tok.text, 10, 64)
		if err != nil {
			return literalExpr{value: tok.number}, nil
		}
		return literalExpr{value: value}, nil
	case tokString:
		p.advance()
		return literalExpr{value: tok.text}, nil
	case tokBlob:
		p.advance()
		return literalExpr{value: tok.blob}, nil
	case tokParam:
		p.advance()
		index := tok.param
		if index <= 0 {
			p.nextParam++
			index = p.nextParam
		} else if index > p.nextParam {
			p.nextParam = index
		}
		return paramExpr{index: index}, nil
	case tokPunct:
		if tok.text == "(" {
			p.advance()
			if p.isKeyword("SELECT") || p.isKeyword("WITH") {
				query, err := p.nestedSelect()
				if err != nil {
					return nil, err
				}
				if err := p.expectPunct(")"); err != nil {
					return nil, err
				}
				return subqueryExpr{stmt: query}, nil
			}
			value, err := p.expression()
			if err != nil {
				return nil, err
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			return value, nil
		}
		if tok.text == "-" {
			p.advance()
			switch next := p.current(); next.kind {
			case tokNumber:
				p.advance()
				if strings.ContainsAny(next.text, ".eE") {
					return literalExpr{value: -next.number}, nil
				}
				value, err := strconv.ParseInt(next.text, 10, 64)
				if err != nil {
					return literalExpr{value: -next.number}, nil
				}
				return literalExpr{value: -value}, nil
			}
		}
		return nil, fmt.Errorf("%w: unexpected %q", ErrInvalidFormat, tok.text)
	case tokIdent:
		p.advance()
		switch strings.ToUpper(tok.text) {
		case "NULL":
			return literalExpr{value: nil}, nil
		case "TRUE":
			return literalExpr{value: int64(1)}, nil
		case "FALSE":
			return literalExpr{value: int64(0)}, nil
		}
		name := tok.text
		table := ""
		// Support table-qualified column names: "t"."col" or t.col.
		if p.acceptPunct(".") {
			if p.acceptPunct("*") {
				return starExpr{table: name}, nil
			}
			qualified, err := p.identifier()
			if err != nil {
				return nil, err
			}
			table = name
			name = qualified
		}
		if p.acceptPunct("(") {
			args, distinct, err := p.callArguments()
			if err != nil {
				return nil, err
			}
			return funcExpr{name: strings.ToUpper(tok.text), args: args, distinct: distinct}, nil
		}
		return columnExpr{table: table, name: name}, nil
	}
	return nil, fmt.Errorf("%w: unexpected token %q", ErrInvalidFormat, tok.text)
}

func tokensText(tokens []token) string {
	var builder strings.Builder
	for i, tok := range tokens {
		if i > 0 {
			builder.WriteByte(' ')
		}
		switch tok.kind {
		case tokString:
			builder.WriteByte('\'')
			builder.WriteString(strings.ReplaceAll(tok.text, "'", "''"))
			builder.WriteByte('\'')
		case tokBlob:
			builder.WriteString("x'")
			for _, b := range tok.blob {
				builder.WriteString(fmt.Sprintf("%02x", b))
			}
			builder.WriteByte('\'')
		default:
			builder.WriteString(tok.text)
		}
	}
	return builder.String()
}

func referenceFromTokens(tokens []token) *Reference {
	for i := 0; i < len(tokens); i++ {
		if tokens[i].kind != tokIdent || !strings.EqualFold(tokens[i].text, "REFERENCES") {
			continue
		}
		if i+1 >= len(tokens) || tokens[i+1].kind != tokIdent {
			return nil
		}
		reference := &Reference{Table: tokens[i+1].text, OnDelete: "NO ACTION", OnUpdate: "NO ACTION"}
		j := i + 2
		if j < len(tokens) && tokens[j].kind == tokPunct && tokens[j].text == "(" {
			if j+1 < len(tokens) && tokens[j+1].kind == tokIdent {
				reference.Column = tokens[j+1].text
			}
			j += 3
		}
		for ; j < len(tokens); j++ {
			if tokens[j].kind != tokIdent || !strings.EqualFold(tokens[j].text, "ON") || j+2 >= len(tokens) {
				continue
			}
			kind := strings.ToUpper(tokens[j+1].text)
			if kind != "DELETE" && kind != "UPDATE" {
				continue
			}
			action := ""
			if tokens[j+2].kind == tokIdent {
				action = strings.ToUpper(tokens[j+2].text)
				if action == "SET" && j+3 < len(tokens) && tokens[j+3].kind == tokIdent {
					action += " " + strings.ToUpper(tokens[j+3].text)
				} else if action == "NO" && j+3 < len(tokens) && tokens[j+3].kind == tokIdent {
					action += " " + strings.ToUpper(tokens[j+3].text)
				}
			}
			if kind == "DELETE" {
				reference.OnDelete = action
			} else {
				reference.OnUpdate = action
			}
		}
		return reference
	}
	return nil
}
