package sqlite

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// ftsShadowSuffix names the ordinary table that stores the inverted index of a
// CREATE VIRTUAL TABLE ... USING fts5 table. Keeping the index in an ordinary
// shadow table means the existing B-tree, pager, WAL and transaction code
// manages its pages without a second storage engine.
const ftsShadowSuffix = "__fts_index"

var ftsShadowColumns = []Column{
	{Name: "term"},
	{Name: "doc"},
	{Name: "col"},
	{Name: "pos"},
}

func ftsShadowName(table string) string { return table + ftsShadowSuffix }

func (db *DB) isFTS5Table(table string) bool {
	entry, ok := db.Table(table)
	if !ok {
		return false
	}
	upper := strings.ToUpper(entry.SQL)
	return strings.Contains(upper, "CREATE VIRTUAL TABLE") && strings.Contains(upper, "USING FTS5")
}

// createVirtualTable creates an FTS5 table backed by an ordinary content
// B-tree plus a shadow inverted-index table.
func (db *DB) createVirtualTable(name string, columns []Column, ifNotExists bool, options map[string]string) error {
	if _, exists := db.Table(name); exists {
		if ifNotExists {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrTableExists, name)
	}
	if len(columns) == 0 {
		return fmt.Errorf("%w: table %s has no columns", ErrInvalidFormat, name)
	}
	tokenizeSpec := ""
	if options != nil {
		tokenizeSpec = options["tokenize"]
	}
	if _, err := parseFTSTokenizer(tokenizeSpec); err != nil {
		return err
	}
	root, err := db.allocatePage()
	if err != nil {
		return err
	}
	builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageLeafTable)
	if err := db.writePage(root, builder.finish(0)); err != nil {
		return err
	}
	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	var maxRowid int64
	for _, row := range schema {
		if row.rowid > maxRowid {
			maxRowid = row.rowid
		}
	}
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = quoteIdent(column.Name)
	}
	sql := fmt.Sprintf(`CREATE VIRTUAL TABLE %s USING fts5(%s)`, quoteIdent(name), strings.Join(quoted, ", "))
	if encoded := encodeFTSOptions(options); encoded != "" {
		sql += " " + encoded
	}
	schema = append(schema, tableRow{
		rowid:  maxRowid + 1,
		values: []any{"table", name, name, int64(root), sql},
	})
	if err := db.rebuildTable(1, schema); err != nil {
		return err
	}
	db.hdr.schemaCookie++
	if err := db.reloadSchema(); err != nil {
		return err
	}
	return db.createTable(ftsShadowName(name), ftsShadowColumns, nil, nil, nil, true, false)
}

// ftsRebuild regenerates the inverted index for table from its current rows.
// Updates are batched inside the caller's write transaction.
func (db *DB) ftsRebuild(table string) error {
	if !db.isFTS5Table(table) {
		return nil
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	content, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	shadow := ftsShadowName(table)
	tokenizer := db.ftsTokenizerFor(table)
	indexRows := make([]tableRow, 0)
	var rowid int64
	for _, row := range content {
		for col := 0; col < len(columns) && col < len(row.values); col++ {
			text, ok := row.values[col].(string)
			if !ok || text == "" {
				continue
			}
			for pos, term := range tokenizer.tokenize(text) {
				rowid++
				indexRows = append(indexRows, tableRow{
					rowid:  rowid,
					values: []any{term, row.rowid, int64(col), int64(pos)},
				})
			}
		}
	}
	return db.writeRows(shadow, indexRows)
}

// ftsTokenize applies the default unicode61-style tokenizer.
func ftsTokenize(text string) []string {
	return defaultFTSTokenizer().tokenize(text)
}

type ftsDocument struct {
	fields map[int][]string
}

type ftsIndex struct {
	docs      map[int64]*ftsDocument
	tokenizer ftsTokenizer
	columns   []string
}

func (db *DB) loadFTSIndex(table string) (*ftsIndex, error) {
	shadow := ftsShadowName(table)
	tokenizer := db.ftsTokenizerFor(table)
	var columnNames []string
	if columns, err := db.Columns(table); err == nil {
		for _, column := range columns {
			columnNames = append(columnNames, column.Name)
		}
	}
	if _, ok := db.Table(shadow); !ok {
		return &ftsIndex{docs: make(map[int64]*ftsDocument), tokenizer: tokenizer, columns: columnNames}, nil
	}
	rows, err := db.loadRawRows(shadow)
	if err != nil {
		return nil, err
	}
	index := &ftsIndex{docs: make(map[int64]*ftsDocument), tokenizer: tokenizer, columns: columnNames}
	type position struct {
		pos  int
		term string
	}
	pending := make(map[int64]map[int][]position)
	add := func(docID int64, col int, pos int, term string) {
		cols := pending[docID]
		if cols == nil {
			cols = make(map[int][]position)
			pending[docID] = cols
		}
		cols[col] = append(cols[col], position{pos: pos, term: term})
	}
	for _, row := range rows {
		if len(row.values) < 4 {
			continue
		}
		term, _ := row.values[0].(string)
		docID, ok := sqliteInt(row.values[1])
		if !ok {
			continue
		}
		col, ok := sqliteInt(row.values[2])
		if !ok {
			continue
		}
		pos, ok := sqliteInt(row.values[3])
		if !ok {
			continue
		}
		add(docID, int(col), int(pos), term)
	}
	for docID, cols := range pending {
		doc := &ftsDocument{fields: make(map[int][]string, len(cols))}
		for col, positions := range cols {
			sort.Slice(positions, func(i, j int) bool { return positions[i].pos < positions[j].pos })
			tokens := make([]string, 0, len(positions))
			for _, item := range positions {
				tokens = append(tokens, item.term)
			}
			doc.fields[col] = tokens
		}
		index.docs[docID] = doc
	}
	return index, nil
}

func sqliteInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case string:
		var parsed int64
		if _, err := fmt.Sscan(typed, &parsed); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// ---- FTS5 query parser and matcher ----

type ftsQuery interface {
	match(doc *ftsDocument, column int) bool
}

type ftsTerm struct {
	term   string
	prefix bool
}

func (t ftsTerm) matches(token string) bool {
	if t.prefix {
		return strings.HasPrefix(token, t.term)
	}
	return token == t.term
}

func (t ftsTerm) match(doc *ftsDocument, column int) bool {
	if doc == nil {
		return false
	}
	for col, tokens := range doc.fields {
		if column >= 0 && col != column {
			continue
		}
		for _, token := range tokens {
			if t.matches(token) {
				return true
			}
		}
	}
	return false
}

type ftsPhrase struct {
	terms []string
}

func (p ftsPhrase) match(doc *ftsDocument, column int) bool {
	if doc == nil || len(p.terms) == 0 {
		return false
	}
	for col, tokens := range doc.fields {
		if column >= 0 && col != column {
			continue
		}
		for start := 0; start+len(p.terms) <= len(tokens); start++ {
			matched := true
			for i, term := range p.terms {
				if tokens[start+i] != term {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}

type ftsAnd struct{ terms []ftsQuery }

func (a ftsAnd) match(doc *ftsDocument, column int) bool {
	for _, term := range a.terms {
		if !term.match(doc, column) {
			return false
		}
	}
	return len(a.terms) > 0
}

type ftsOr struct{ terms []ftsQuery }

func (o ftsOr) match(doc *ftsDocument, column int) bool {
	for _, term := range o.terms {
		if term.match(doc, column) {
			return true
		}
	}
	return false
}

type ftsNot struct{ term ftsQuery }

func (n ftsNot) match(doc *ftsDocument, column int) bool {
	return !n.term.match(doc, column)
}

func parseFTSQuery(text string) ftsQuery {
	return parseFTSQueryWith(text, defaultFTSTokenizer())
}

func parseFTSQueryWith(text string, tokenizer ftsTokenizer) ftsQuery {
	parts := splitFTSQuery(text)
	if len(parts) == 0 {
		return ftsAnd{}
	}
	var ors []ftsQuery
	var ands []ftsQuery
	negateNext := false
	flushAnd := func() {
		if len(ands) == 0 {
			return
		}
		group := ftsAnd{terms: ands}
		if len(ors) == 0 {
			ors = []ftsQuery{group}
		} else {
			ors = append(ors, group)
		}
		ands = nil
	}
	for _, part := range parts {
		switch part {
		case "OR":
			flushAnd()
		case "AND":
			continue
		case "NOT":
			if len(ands) == 0 {
				negateNext = true
			} else {
				negateNext = true
			}
		default:
			var term ftsQuery
			if strings.HasPrefix(part, `"`) && strings.HasSuffix(part, `"`) && len(part) >= 2 {
				tokens := tokenizer.tokenize(strings.Trim(part, `"`))
				if len(tokens) > 1 {
					term = ftsPhrase{terms: tokens}
				} else if len(tokens) == 1 {
					term = ftsTerm{term: tokens[0]}
				}
			} else {
				prefix := strings.HasSuffix(part, "*")
				cleaned := strings.TrimSuffix(part, "*")
				tokens := tokenizer.tokenize(cleaned)
				if len(tokens) == 0 {
					continue
				}
				if len(tokens) > 1 {
					terms := make([]ftsQuery, len(tokens))
					for i, token := range tokens {
						terms[i] = ftsTerm{term: token, prefix: prefix && i == len(tokens)-1}
					}
					term = ftsAnd{terms: terms}
				} else {
					term = ftsTerm{term: tokens[0], prefix: prefix}
				}
			}
			if term == nil {
				continue
			}
			if negateNext {
				term = ftsNot{term: term}
				negateNext = false
			}
			ands = append(ands, term)
		}
	}
	flushAnd()
	if len(ors) == 0 {
		return ftsAnd{}
	}
	if len(ors) == 1 {
		return ors[0]
	}
	return ftsOr{terms: ors}
}

func splitFTSQuery(text string) []string {
	var parts []string
	var builder strings.Builder
	inQuote := false
	flush := func() {
		if builder.Len() > 0 {
			parts = append(parts, builder.String())
			builder.Reset()
		}
	}
	for _, r := range text {
		if r == '"' {
			inQuote = !inQuote
			builder.WriteRune(r)
			continue
		}
		if !inQuote && unicode.IsSpace(r) {
			flush()
			continue
		}
		builder.WriteRune(r)
	}
	flush()
	return parts
}

// evalFTSExpr evaluates UPDATE/DELETE WHERE expressions containing MATCH.
func evalFTSExpr(expr sqlExpr, row map[string]any, args []any, table string, rowid int64, index *ftsIndex, columns []Column) (any, error) {
	switch typed := expr.(type) {
	case matchExpr:
		column := -1
		if ref, ok := typed.expr.(columnExpr); ok {
			if strings.EqualFold(ref.name, table) || ref.name == "" {
				column = -1
			} else {
				for i, col := range columns {
					if strings.EqualFold(col.Name, ref.name) {
						column = i
						break
					}
				}
			}
		}
		value, err := evalSQLExpr(typed.query, row, args)
		if err != nil {
			return nil, err
		}
		text, ok := value.(string)
		if !ok {
			return false, nil
		}
		matched := parseFTSQueryWith(text, index.tokenizer).match(index.docs[rowid], column)
		if typed.not {
			matched = !matched
		}
		return matched, nil
	case notExpr:
		value, err := evalFTSExpr(typed.expr, row, args, table, rowid, index, columns)
		if err != nil {
			return nil, err
		}
		return !truthy(value), nil
	case binaryExpr:
		if typed.op != "AND" && typed.op != "OR" {
			break
		}
		left, err := evalFTSExpr(typed.left, row, args, table, rowid, index, columns)
		if err != nil {
			return nil, err
		}
		if typed.op == "AND" && !truthy(left) {
			return false, nil
		}
		if typed.op == "OR" && truthy(left) {
			return true, nil
		}
		right, err := evalFTSExpr(typed.right, row, args, table, rowid, index, columns)
		if err != nil {
			return nil, err
		}
		return truthy(right), nil
	}
	return evalSQLExpr(expr, row, args)
}

// evalMatch evaluates query.Match against a row using the table's FTS index.
func (e *selectEngine) evalMatch(expr query.Match, row evalRow) (bool, error) {
	tableName := row.tableName
	if tableName == "" {
		return false, fmt.Errorf("%w: MATCH requires a table source", ErrNotSupported)
	}
	column := -1
	if ref, ok := expr.Expr.(query.Column); ok {
		if strings.EqualFold(ref.Name, tableName) {
			// Table-level match.
		} else if ref.Table != "" && strings.EqualFold(ref.Table, tableName) {
			columns, err := e.db.Columns(tableName)
			if err != nil {
				return false, err
			}
			for i, col := range columns {
				if strings.EqualFold(col.Name, ref.Name) {
					column = i
					break
				}
			}
			if column < 0 {
				return false, fmt.Errorf("%w: unknown FTS column %q", ErrInvalidFormat, ref.Name)
			}
		} else {
			columns, err := e.db.Columns(tableName)
			if err != nil {
				return false, err
			}
			for i, col := range columns {
				if strings.EqualFold(col.Name, ref.Name) {
					column = i
					break
				}
			}
		}
	}
	value, err := e.eval(expr.Query, row)
	if err != nil {
		return false, err
	}
	queryText, ok := value.(string)
	if !ok {
		return false, nil
	}
	if e.ftsIndexes == nil {
		e.ftsIndexes = make(map[string]*ftsIndex)
	}
	index, ok := e.ftsIndexes[tableName]
	if !ok {
		index, err = e.db.loadFTSIndex(tableName)
		if err != nil {
			return false, err
		}
		e.ftsIndexes[tableName] = index
	}
	if e.ftsQueries == nil {
		e.ftsQueries = make(map[string]ftsQuery)
	}
	cacheKey := tableName + "\x1f" + queryText
	parsed, ok := e.ftsQueries[cacheKey]
	if !ok {
		parsed = parseFTSQueryWith(queryText, index.tokenizer)
		e.ftsQueries[cacheKey] = parsed
	}
	if e.ftsLast == nil {
		e.ftsLast = make(map[string]ftsQuery)
	}
	e.ftsLast[tableName] = parsed
	docID := row.rowids[lowerKey(tableName)]
	if docID == 0 {
		docID = row.rowids["rowid"]
	}
	matched := parsed.match(index.docs[docID], column)
	if expr.Not {
		matched = !matched
	}
	return matched, nil
}
