package sqlite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// indexInfo describes an index stored in sqlite_master.
type indexInfo struct {
	Name    string
	Table   string
	Root    uint32
	Columns []string
	// exprs holds, at the positions of Columns that are expressions, their
	// parsed form.
	exprs  []sqlExpr
	Unique bool
	// Where is the condition of a partial index and filter its parsed form.
	Where  string
	filter sqlExpr
	// ascendingBinary says the entries are ordered as the evaluator compares
	// values, so that reads can seek in the index.
	ascendingBinary bool
}

// CreateIndex builds a real SQLite index B-tree over existing rows.
func (db *DB) CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) error {
	return db.writeTransaction(func() error {
		return db.createIndex(table, name, columns, unique)
	})
}

// DropIndex removes an index and frees its pages.
func (db *DB) DropIndex(ctx context.Context, name string) error {
	return db.writeTransaction(func() error { return db.dropIndex(name) })
}

// DropIndexIfExists removes an index and ignores a missing index. Migrations
// use it when altering unique constraints that older schemas may not have.
func (db *DB) DropIndexIfExists(ctx context.Context, name string) error {
	return db.writeTransaction(func() error {
		err := db.dropIndex(name)
		if errors.Is(err, ErrNoSuchTable) {
			return nil
		}
		return err
	})
}

// Transaction-bound variants used by migrations.
func (tx *Tx) CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.createIndex(table, name, columns, unique)
}

func (tx *Tx) DropIndex(ctx context.Context, name string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.dropIndex(name)
}

// DropIndexIfExists is the transaction-bound form of DB.DropIndexIfExists.
func (tx *Tx) DropIndexIfExists(ctx context.Context, name string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	err := tx.db.dropIndex(name)
	if errors.Is(err, ErrNoSuchTable) {
		return nil
	}
	return err
}

func (db *DB) createIndex(table, name string, columns []string, unique bool) error {
	return db.createPartialIndex(table, name, columns, unique, "")
}

func (db *DB) createPartialIndex(table, name string, columns []string, unique bool, where string) error {
	if _, exists := db.Table(table); !exists {
		return fmt.Errorf("%w: %s", ErrNoSuchTable, table)
	}
	if len(columns) == 0 {
		return fmt.Errorf("%w: index %s has no columns", ErrInvalidFormat, name)
	}
	tableColumns, err := db.Columns(table)
	if err != nil {
		return err
	}
	parts := make([]string, len(columns))
	rendered := make([]string, len(columns))
	for i, column := range columns {
		if findColumn(tableColumns, column) >= 0 {
			parts[i], rendered[i] = column, quoteIdent(column)
			continue
		}
		parts[i] = splitDirection(column)
		if findColumn(tableColumns, parts[i]) >= 0 {
			rendered[i] = quoteIdent(parts[i])
			continue
		}
		if plainIdentifier.MatchString(parts[i]) {
			return fmt.Errorf("%w: %s has no column %s", ErrNoSuchTable, table, column)
		}
		if _, err := parseIndexExpression(parts[i], tableColumns); err != nil {
			return err
		}
		rendered[i] = parts[i]
	}
	columns = parts
	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	for _, row := range schema {
		if len(row.values) < 5 {
			continue
		}
		if existing, _ := row.values[1].(string); existing == name {
			existingTable, _ := row.values[2].(string)
			existingSQL, _ := row.values[4].(string)
			existingColumns, existingUnique := parseIndexSQL(existingSQL)
			if existingTable == table && existingUnique == unique && equalColumnNames(existingColumns, columns) &&
				indexWhere(existingSQL) == where {
				return nil
			}
			return fmt.Errorf("%w: %s already exists", ErrTableExists, name)
		}
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	root, err := db.allocatePage()
	if err != nil {
		return err
	}
	sql := indexSQL(name, table, rendered, unique)
	if where != "" {
		sql += " WHERE " + where
	}
	info, err := newIndexInfo(name, table, root, sql)
	if err != nil {
		return err
	}
	if err := db.buildIndex(info, rows, nil); err != nil {
		return err
	}
	var maxRowid int64
	for _, row := range schema {
		if row.rowid > maxRowid {
			maxRowid = row.rowid
		}
	}
	schema = append(schema, tableRow{
		rowid: maxRowid + 1,
		values: []any{
			"index",
			name,
			table,
			int64(root),
			sql,
		},
	})
	if err := db.rebuildTable(1, schema); err != nil {
		return err
	}
	db.hdr.schemaCookie++
	return nil
}

func equalColumnNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

// indexSQL builds a CREATE INDEX statement from already quoted columns and
// expressions.
func indexSQL(name, table string, parts []string, unique bool) string {
	prefix := "CREATE INDEX "
	if unique {
		prefix = "CREATE UNIQUE INDEX "
	}
	return prefix + quoteIdent(name) + " ON " + quoteIdent(table) + " (" + strings.Join(parts, ", ") + ")"
}

// rewriteIndexSQL renames an index or its table, keeping the column list and
// any WHERE condition as written.
func rewriteIndexSQL(name, table, sql string) string {
	open := strings.IndexByte(sql, '(')
	if open < 0 {
		return sql
	}
	prefix := "CREATE INDEX "
	if strings.Contains(asciiUpper(sql[:open]), "UNIQUE") {
		prefix = "CREATE UNIQUE INDEX "
	}
	return prefix + quoteIdent(name) + " ON " + quoteIdent(table) + " " + sql[open:]
}

func (db *DB) dropIndex(name string) error {
	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	var index indexInfo
	found := false
	kept := make([]tableRow, 0, len(schema))
	for _, row := range schema {
		if len(row.values) < 5 {
			kept = append(kept, row)
			continue
		}
		entryType, _ := row.values[0].(string)
		indexName, _ := row.values[1].(string)
		if entryType == "index" && indexName == name {
			table, _ := row.values[2].(string)
			root, _ := row.values[3].(int64)
			sql, _ := row.values[4].(string)
			columns, unique := parseIndexSQL(sql)
			index = indexInfo{Name: name, Table: table, Root: uint32(root), Columns: columns, Unique: unique}
			found = true
			continue
		}
		kept = append(kept, row)
	}
	if !found {
		return fmt.Errorf("%w: index %s", ErrNoSuchTable, name)
	}
	pages, err := db.collectIndexPages(index.Root)
	if err != nil {
		return err
	}
	if err := db.rebuildTable(1, kept); err != nil {
		return err
	}
	for page := range pages {
		if err := db.freePage(page); err != nil {
			return err
		}
	}
	db.hdr.schemaCookie++
	return nil
}

func (db *DB) indexesFor(table string) ([]indexInfo, error) {
	rows, err := db.schemaRows()
	if err != nil {
		return nil, err
	}
	var out []indexInfo
	for _, row := range rows {
		if len(row.values) < 5 {
			continue
		}
		entryType, _ := row.values[0].(string)
		if entryType != "index" {
			continue
		}
		tblName, _ := row.values[2].(string)
		if tblName != table {
			continue
		}
		sql, _ := row.values[4].(string)
		if sql == "" {
			continue // autoindexes from external DDL are not maintained
		}
		name, _ := row.values[1].(string)
		root, _ := row.values[3].(int64)
		info, err := newIndexInfo(name, table, uint32(root), sql)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

func parseIndexSQL(sql string) ([]string, bool) {
	open := strings.IndexByte(sql, '(')
	unique := strings.Contains(strings.ToUpper(sql[:max(open, 0)]), "UNIQUE")
	closeIndex := -1
	depth := 0
	var quote byte
	for i := max(open, 0); i < len(sql) && closeIndex < 0; i++ {
		switch c := sql[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				closeIndex = i
			}
		}
	}
	if open < 0 || closeIndex <= open {
		return nil, unique
	}
	var columns []string
	for _, part := range splitTopLevel(sql[open+1 : closeIndex]) {
		part = strings.TrimSpace(part)
		if index := strings.Index(strings.ToUpper(part), " COLLATE "); index > 0 {
			part = part[:index]
		}
		part = splitDirection(part)
		if plainIdentifier.MatchString(part) {
			part = strings.Trim(part, "\"`[]")
		}
		if part != "" {
			columns = append(columns, part)
		}
	}
	return columns, unique
}

type indexEntry struct {
	key     []any
	payload []byte
}

type indexNode struct {
	page    uint32
	maxKey  []any
	payload []byte
}

func (db *DB) buildIndex(info indexInfo, rows []tableRow, oldPages map[uint32]bool) error {
	columns, err := db.Columns(info.Table)
	if err != nil {
		return err
	}
	ipk := findIntPrimaryKey(columns)
	withoutRowID := db.withoutRowID(info.Table)
	var keyPositions []int
	if withoutRowID {
		for i, column := range columns {
			if column.PrimaryKey {
				keyPositions = append(keyPositions, i)
			}
		}
		if len(keyPositions) == 0 {
			return fmt.Errorf("%w: WITHOUT ROWID table %s has no primary key", ErrInvalidFormat, info.Table)
		}
	}
	entries := make([]indexEntry, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		values := effectiveValues(row.values, ipk, row.rowid)
		if covered, err := info.covers(columns, values); err != nil {
			return err
		} else if !covered {
			continue
		}
		key, err := info.keyValues(columns, values)
		if err != nil {
			return err
		}
		uniqueKey := make([]string, 0, len(key))
		hasNull := false
		for _, value := range key {
			if value == nil {
				hasNull = true
			}
			normalized := value
			if number, ok := normalizeNumber(value); ok {
				normalized = number
			}
			uniqueKey = append(uniqueKey, fmt.Sprintf("%T:%v", normalized, normalized))
		}
		if info.Unique && !hasNull {
			signature := strings.Join(uniqueKey, "|")
			if _, duplicate := seen[signature]; duplicate {
				return fmt.Errorf("%w: duplicate key for unique index %s", ErrConstraint, info.Name)
			}
			seen[signature] = struct{}{}
		}
		if withoutRowID {
			for _, position := range keyPositions {
				var value any
				if position < len(values) {
					value = values[position]
				}
				key = append(key, value)
			}
		} else {
			key = append(key, row.rowid)
		}
		payload, err := db.encodeRecord(key)
		if err != nil {
			return err
		}
		entries = append(entries, indexEntry{key: key, payload: payload})
	}
	sort.Slice(entries, func(i, j int) bool {
		return compareIndexKeys(entries[i].key, entries[j].key) < 0
	})

	// The tree is loaded bottom up. Index interior cells are entries of their
	// own, so every page break moves one entry to the level above. No page may
	// end up without cells; a full page holds at least three, so the last one
	// can always borrow from its neighbour.
	type buildNode struct {
		page     uint32
		entries  []indexEntry
		children []*buildNode
		cells    []indexEntry
	}
	var level []*buildNode
	var separators []indexEntry // separators[i] sorts between level[i] and level[i+1]
	for i := 0; ; {
		page, err := db.allocatePage()
		if err != nil {
			return err
		}
		builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageLeafIndex)
		start := i
		for i < len(entries) && builder.reserve(db.indexCellSize(0, len(entries[i].payload))) {
			i++
		}
		node := &buildNode{page: page, entries: entries[start:i]}
		level = append(level, node)
		if i == len(entries) {
			break
		}
		if i == start {
			return fmt.Errorf("sqlite: index entry is too large")
		}
		if i == len(entries)-1 {
			// Keep the last entry for the next leaf.
			i--
			node.entries = entries[start:i]
		}
		separators = append(separators, entries[i])
		i++
	}
	for len(level) > 1 {
		var next []*buildNode
		var promoted []indexEntry
		for i := 0; i < len(level); {
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageInteriorIndex)
			j := i + 1
			for j < len(level) && builder.reserve(db.indexCellSize(4, len(separators[j-1].payload))) {
				j++
			}
			if j == len(level)-1 {
				j--
			}
			if j-i < 2 {
				return fmt.Errorf("sqlite: index entry is too large")
			}
			page, err := db.allocatePage()
			if err != nil {
				return err
			}
			next = append(next, &buildNode{page: page, children: level[i:j], cells: separators[i : j-1]})
			if j < len(level) {
				promoted = append(promoted, separators[j-1])
			}
			i = j
		}
		level, separators = next, promoted
	}
	var writeNode func(*buildNode) error
	writeNode = func(node *buildNode) error {
		if len(node.children) == 0 {
			builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageLeafIndex)
			for _, entry := range node.entries {
				cell, err := db.buildIndexCell(0, entry.payload)
				if err != nil {
					return err
				}
				if !builder.addCell(cell) {
					return fmt.Errorf("sqlite: could not fit index cell")
				}
			}
			return db.writePage(node.page, builder.finish(0))
		}
		for _, child := range node.children {
			if err := writeNode(child); err != nil {
				return err
			}
		}
		builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageInteriorIndex)
		for k := 0; k < len(node.children)-1; k++ {
			cell, err := db.buildIndexCell(node.children[k].page, node.cells[k].payload)
			if err != nil {
				return err
			}
			if !builder.addCell(cell) {
				return fmt.Errorf("sqlite: could not fit index interior cell")
			}
		}
		return db.writePage(node.page, builder.finish(node.children[len(node.children)-1].page))
	}
	if err := writeNode(level[0]); err != nil {
		return err
	}
	final := level[0]
	if final.page != info.Root {
		if err := db.installRoot(info.Root, final.page); err != nil {
			return err
		}
		if err := db.freePage(final.page); err != nil {
			return err
		}
	}
	for page := range oldPages {
		if page == info.Root || page == final.page {
			continue
		}
		if err := db.freePage(page); err != nil {
			return err
		}
	}
	return nil
}

// rebuildTableIndexes refreshes every index of a table after a table rewrite.
func (db *DB) rebuildTableIndexes(table string, rows []tableRow) error {
	indexes, err := db.indexesFor(table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		oldPages, err := db.collectIndexPages(index.Root)
		if err != nil {
			return err
		}
		if err := db.buildIndex(index, rows, oldPages); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) indexLocalPayloadSize(payloadLength int) int {
	usable := db.p.usableSize()
	maxLocal := ((usable-12)*64)/255 - 23
	if payloadLength <= maxLocal {
		return payloadLength
	}
	minLocal := ((usable-12)*32)/255 - 23
	k := minLocal + (payloadLength-minLocal)%(usable-4)
	if k <= maxLocal {
		return k
	}
	return minLocal
}

func (db *DB) indexCellSize(prefix, payloadLength int) int {
	local := db.indexLocalPayloadSize(payloadLength)
	size := prefix + len(appendVarint(uint64(payloadLength))) + local
	if local < payloadLength {
		size += 4
	}
	return size
}

func (db *DB) buildIndexCell(child uint32, payload []byte) ([]byte, error) {
	local := db.indexLocalPayloadSize(len(payload))
	cell := make([]byte, 0, len(payload)+16)
	if child != 0 {
		cell = append(cell, byte(child>>24), byte(child>>16), byte(child>>8), byte(child))
	}
	cell = append(cell, appendVarint(uint64(len(payload)))...)
	cell = append(cell, payload[:local]...)
	if local == len(payload) {
		return cell, nil
	}
	remaining := payload[local:]
	chunk := db.p.usableSize() - 4
	count := (len(remaining) + chunk - 1) / chunk
	pages := make([]uint32, 0, count)
	for i := 0; i < count; i++ {
		page, err := db.allocatePage()
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	for i, pageNumber := range pages {
		page := make([]byte, db.p.h.PageSize)
		if i+1 < len(pages) {
			put32(page[0:4], pages[i+1])
		}
		start := i * chunk
		end := start + chunk
		if end > len(remaining) {
			end = len(remaining)
		}
		copy(page[4:], remaining[start:end])
		if err := db.writePage(pageNumber, page); err != nil {
			return nil, err
		}
	}
	var first [4]byte
	put32(first[:], pages[0])
	return append(cell, first[:]...), nil
}

func (db *DB) collectIndexPages(root uint32) (map[uint32]bool, error) {
	pages := make(map[uint32]bool)
	var walk func(uint32) error
	walk = func(number uint32) error {
		if pages[number] {
			return nil
		}
		pages[number] = true
		page, err := db.p.page(number)
		if err != nil {
			return err
		}
		pageType := page[0]
		cells := int(be16(page[3:5]))
		switch pageType {
		case pageLeafIndex:
			for i := 0; i < cells; i++ {
				offset := int(be16(page[8+2*i:]))
				payloadLength, n := readVarint(page[offset:])
				if n == 0 {
					return fmt.Errorf("%w: truncated index cell", ErrCorrupt)
				}
				local := db.indexLocalPayloadSize(int(payloadLength))
				if local < int(payloadLength) {
					overflowOffset := offset + n + local
					if overflowOffset+4 > len(page) {
						return fmt.Errorf("%w: truncated index overflow pointer", ErrCorrupt)
					}
					if err := db.collectOverflow(be32(page[overflowOffset:]), pages); err != nil {
						return err
					}
				}
			}
		case pageInteriorIndex:
			for i := 0; i < cells; i++ {
				offset := int(be16(page[12+2*i:]))
				if err := walk(be32(page[offset:])); err != nil {
					return err
				}
				payloadLength, n := readVarint(page[offset+4:])
				if n == 0 {
					return fmt.Errorf("%w: truncated index cell", ErrCorrupt)
				}
				local := db.indexLocalPayloadSize(int(payloadLength))
				if local < int(payloadLength) {
					overflowOffset := offset + 4 + n + local
					if overflowOffset+4 > len(page) {
						return fmt.Errorf("%w: truncated index overflow pointer", ErrCorrupt)
					}
					if err := db.collectOverflow(be32(page[overflowOffset:]), pages); err != nil {
						return err
					}
				}
			}
			if err := walk(be32(page[8:12])); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: unexpected index page type 0x%02x", ErrCorrupt, pageType)
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	return pages, nil
}

func (db *DB) collectOverflow(first uint32, pages map[uint32]bool) error {
	overflow := first
	guard := 0
	for overflow != 0 {
		guard++
		if guard > int(db.p.pageCount())+1 {
			return fmt.Errorf("%w: overflow chain loops", ErrCorrupt)
		}
		if pages[overflow] {
			return nil
		}
		pages[overflow] = true
		page, err := db.p.page(overflow)
		if err != nil {
			return err
		}
		overflow = be32(page[0:4])
	}
	return nil
}

func compareIndexKeys(left, right []any) int {
	for i := 0; i < len(left) && i < len(right); i++ {
		if cmp := compareIndexValue(left[i], right[i]); cmp != 0 {
			return cmp
		}
	}
	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	}
	return 0
}

func compareIndexValue(left, right any) int {
	leftRank, rightRank := storageRank(left), storageRank(right)
	if leftRank != rightRank {
		if leftRank < rightRank {
			return -1
		}
		return 1
	}
	switch leftRank {
	case 0:
		return 0
	case 1:
		l, _ := indexNumber(left)
		r, _ := indexNumber(right)
		switch {
		case l < r:
			return -1
		case l > r:
			return 1
		}
		return 0
	case 2:
		if l, ok := left.(string); ok {
			if r, ok := right.(string); ok {
				return strings.Compare(l, r)
			}
		}
		return strings.Compare(fmt.Sprint(left), fmt.Sprint(right))
	case 3:
		return bytes.Compare(indexBytes(left), indexBytes(right))
	}
	return 0
}

func storageRank(value any) int {
	switch value.(type) {
	case nil:
		return 0
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, bool:
		return 1
	case string:
		return 2
	case []byte:
		return 3
	}
	return 2
}

func indexNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	}
	if parsed, err := strconv.ParseFloat(fmt.Sprint(value), 64); err == nil {
		return parsed, true
	}
	return 0, false
}

func indexBytes(value any) []byte {
	switch typed := value.(type) {
	case []byte:
		return typed
	case string:
		return []byte(typed)
	}
	return []byte(fmt.Sprint(value))
}
