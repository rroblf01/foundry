// Package sqlite implements Foundry's built-in SQLite engine.
//
// The package speaks SQLite's on-disk format directly: it does not use cgo, the
// sqlite3 command line tool or any third-party library. The reader in this
// file is the foundation of the ORM backend and of the migration engine.
package sqlite

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

// headerSize is the size of the SQLite database header.
const headerSize = 100

// fileMagic identifies a SQLite 3 database.
const fileMagic = "SQLite format 3\x00"

// Page types stored in the first byte of every B-tree page.
const (
	pageInteriorIndex = 0x02
	pageInteriorTable = 0x05
	pageLeafIndex     = 0x0a
	pageLeafTable     = 0x0d
)

// Sentinel errors.
var (
	// ErrInvalidFormat reports a file that is not a valid SQLite database.
	ErrInvalidFormat = errors.New("sqlite: invalid database file")

	// ErrWAL reports an invalid or unreadable write-ahead log. Valid WAL
	// files are replayed and checkpointed when the database is opened.
	ErrWAL = errors.New("sqlite: invalid write-ahead log")

	// ErrUnsupportedEncoding reports a database with an unknown text
	// encoding. UTF-8, UTF-16LE and UTF-16BE are supported.
	ErrUnsupportedEncoding = errors.New("sqlite: unsupported text encoding")

	// ErrWithoutRowID is retained for compatibility. WITHOUT ROWID tables are
	// supported and the engine no longer returns this sentinel.
	//
	// Deprecated: WITHOUT ROWID tables are supported; this sentinel will be
	// removed in 2.0.
	ErrWithoutRowID = errors.New("sqlite: WITHOUT ROWID tables are not supported yet")

	// ErrCorrupt reports a structural problem inside the file.
	ErrCorrupt = errors.New("sqlite: corrupt database")
)

// header holds the fields of the 100-byte database header that the reader
// needs.
type header struct {
	PageSize     int
	Reserved     int
	Pages        uint32
	WriteVersion byte
	ReadVersion  byte
	Encoding     uint32
}

func parseHeader(b []byte) (header, error) {
	var h header
	if len(b) < headerSize {
		return h, fmt.Errorf("%w: file is shorter than the header", ErrInvalidFormat)
	}
	if string(b[0:16]) != fileMagic {
		return h, fmt.Errorf("%w: bad magic", ErrInvalidFormat)
	}
	pageSize := int(be16(b[16:18]))
	if pageSize == 1 {
		pageSize = 65536
	}
	if pageSize < 512 || pageSize > 65536 || pageSize&(pageSize-1) != 0 {
		return h, fmt.Errorf("%w: invalid page size %d", ErrInvalidFormat, pageSize)
	}
	reserved := int(b[20])
	if reserved >= pageSize {
		return h, fmt.Errorf("%w: reserved space %d does not fit in page size %d", ErrInvalidFormat, reserved, pageSize)
	}
	encoding := be32(b[56:60])
	if encoding == 0 {
		encoding = 1 // databases created before text encodings were recorded
	}
	if encoding != 1 && encoding != 2 && encoding != 3 {
		return h, fmt.Errorf("%w: encoding %d", ErrUnsupportedEncoding, encoding)
	}
	h = header{
		PageSize:     pageSize,
		Reserved:     reserved,
		Pages:        be32(b[28:32]),
		WriteVersion: b[18],
		ReadVersion:  b[19],
		Encoding:     encoding,
	}
	return h, nil
}

func put16(b []byte, value uint16) {
	if len(b) >= 2 {
		binary.BigEndian.PutUint16(b, value)
	}
}

func put32(b []byte, value uint32) {
	if len(b) >= 4 {
		binary.BigEndian.PutUint32(b, value)
	}
}

func be16(b []byte) uint16 {
	if len(b) < 2 {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func be32(b []byte) uint32 {
	if len(b) < 4 {
		return 0
	}
	return binary.BigEndian.Uint32(b)
}

// readVarint decodes a SQLite variable-length integer of up to nine bytes and
// returns the value and the number of bytes consumed. A zero length means the
// buffer was truncated.
func readVarint(b []byte) (uint64, int) {
	var value uint64
	for i := 0; i < 9; i++ {
		if i >= len(b) {
			return 0, 0
		}
		current := b[i]
		if i == 8 {
			value = (value << 8) | uint64(current)
			return value, 9
		}
		value = (value << 7) | uint64(current&0x7f)
		if current&0x80 == 0 {
			return value, i + 1
		}
	}
	return 0, 0
}

// decodeRecord splits a UTF-8 record payload into its column values.
func decodeRecord(payload []byte) ([]any, error) {
	return decodeRecordWithEncoding(payload, 1)
}

func decodeRecordWithEncoding(payload []byte, encoding uint32) ([]any, error) {
	headerLength, n := readVarint(payload)
	if n == 0 {
		return nil, fmt.Errorf("%w: truncated record header", ErrCorrupt)
	}
	if headerLength < uint64(n) || headerLength > uint64(len(payload)) {
		return nil, fmt.Errorf("%w: record header length %d out of range", ErrCorrupt, headerLength)
	}
	headerBytes := payload[n:headerLength]
	body := payload[headerLength:]
	values := make([]any, 0, 8)
	position := 0
	column := 0
	for offset := 0; offset < len(headerBytes); {
		serial, consumed := readVarint(headerBytes[offset:])
		if consumed == 0 {
			return nil, fmt.Errorf("%w: truncated serial type", ErrCorrupt)
		}
		value, size, err := decodeSerial(serial, body[position:])
		if err != nil {
			return nil, fmt.Errorf("%w: column %d: %v", ErrCorrupt, column, err)
		}
		if text, ok := value.(string); ok && encoding != 1 {
			decoded, err := decodeText(text, encoding)
			if err != nil {
				return nil, fmt.Errorf("%w: column %d text: %v", ErrCorrupt, column, err)
			}
			value = decoded
		}
		values = append(values, value)
		position += size
		offset += consumed
		column++
	}
	return values, nil
}

func decodeText(raw string, encoding uint32) (string, error) {
	if encoding == 1 {
		return raw, nil
	}
	data := []byte(raw)
	if len(data)%2 != 0 {
		return "", errors.New("odd UTF-16 byte count")
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		if encoding == 2 {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		} else {
			units[i] = binary.BigEndian.Uint16(data[i*2:])
		}
	}
	return string(utf16.Decode(units)), nil
}

func encodeText(value string, encoding uint32) []byte {
	if encoding == 1 {
		return []byte(value)
	}
	units := utf16.Encode([]rune(value))
	data := make([]byte, len(units)*2)
	for i, unit := range units {
		if encoding == 2 {
			binary.LittleEndian.PutUint16(data[i*2:], unit)
		} else {
			binary.BigEndian.PutUint16(data[i*2:], unit)
		}
	}
	return data
}

func decodeSerial(serial uint64, body []byte) (any, int, error) {
	switch serial {
	case 0:
		return nil, 0, nil
	case 1:
		if len(body) < 1 {
			return nil, 0, errors.New("truncated int8")
		}
		return int64(int8(body[0])), 1, nil
	case 2:
		if len(body) < 2 {
			return nil, 0, errors.New("truncated int16")
		}
		return int64(int16(be16(body))), 2, nil
	case 3:
		if len(body) < 3 {
			return nil, 0, errors.New("truncated int24")
		}
		value := int32(uint32(body[0])<<16 | uint32(body[1])<<8 | uint32(body[2]))
		if value&0x800000 != 0 {
			value |= ^0xffffff
		}
		return int64(value), 3, nil
	case 4:
		if len(body) < 4 {
			return nil, 0, errors.New("truncated int32")
		}
		return int64(int32(be32(body))), 4, nil
	case 5:
		if len(body) < 6 {
			return nil, 0, errors.New("truncated int48")
		}
		value := int64(uint64(body[0])<<40 | uint64(body[1])<<32 | uint64(body[2])<<24 |
			uint64(body[3])<<16 | uint64(body[4])<<8 | uint64(body[5]))
		if value&0x800000000000 != 0 {
			value |= ^int64(0xffffffffffff)
		}
		return value, 6, nil
	case 6:
		if len(body) < 8 {
			return nil, 0, errors.New("truncated int64")
		}
		return int64(binary.BigEndian.Uint64(body)), 8, nil
	case 7:
		if len(body) < 8 {
			return nil, 0, errors.New("truncated float64")
		}
		return math.Float64frombits(binary.BigEndian.Uint64(body)), 8, nil
	case 8:
		return int64(0), 0, nil
	case 9:
		return int64(1), 0, nil
	case 10, 11:
		return nil, 0, fmt.Errorf("reserved serial type %d", serial)
	}
	length := int((serial - 12) / 2)
	if length < 0 || length > len(body) {
		return nil, 0, fmt.Errorf("truncated value of %d bytes", length)
	}
	if serial%2 == 0 {
		return append([]byte(nil), body[:length]...), length, nil
	}
	return string(body[:length]), length, nil
}

// parseColumns extracts the column definitions of a CREATE TABLE statement.
// It is intentionally small: SQLite stores the original SQL text in
// sqlite_master, and Foundry only needs the column names and types.
func parseColumns(createSQL string) ([]Column, error) {
	open := strings.IndexByte(createSQL, '(')
	if open < 0 {
		return nil, ErrInvalidFormat
	}
	depth := 0
	closeIndex := -1
	inSingle, inDouble, inBracket, inBacktick := false, false, false, false
	for i := open; i < len(createSQL); i++ {
		c := createSQL[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case inDouble:
			if c == '"' {
				inDouble = false
			}
		case inBracket:
			if c == ']' {
				inBracket = false
			}
		case inBacktick:
			if c == '`' {
				inBacktick = false
			}
		case c == '\'':
			inSingle = true
		case c == '"':
			inDouble = true
		case c == '[':
			inBracket = true
		case c == '`':
			inBacktick = true
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				closeIndex = i
			}
		}
		if closeIndex >= 0 {
			break
		}
	}
	if closeIndex < 0 {
		return nil, ErrInvalidFormat
	}
	definitions := splitTopLevel(createSQL[open+1 : closeIndex])
	var columns []Column
	for _, definition := range definitions {
		definition = strings.TrimSpace(definition)
		if definition == "" {
			continue
		}
		first := strings.ToUpper(firstWord(definition))
		switch first {
		case "CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN":
			continue
		}
		name, rest := parseIdentifier(definition)
		if name == "" {
			continue
		}
		column := Column{Name: name, DeclType: columnDeclType(rest)}
		upper := asciiUpper(definition)
		if strings.Contains(upper, "PRIMARY KEY") {
			column.PrimaryKey = true
		}
		column.NotNull, column.Unique, column.DefaultSQL = columnOptions(withoutGenerated(rest))
		column.References = parseReferenceSQL(rest)
		column.Checks = columnChecks(rest)
		column.Collate = columnCollate(rest)
		column.GeneratedSQL = columnGenerated(rest)
		if index := strings.Index(asciiUpper(column.DeclType),
			" PRIMARY"); index >= 0 {
			column.DeclType = strings.TrimSpace(column.DeclType[:index])
		}
		columns = append(columns, column)
	}
	if len(columns) == 0 {
		return nil, ErrInvalidFormat
	}
	return columns, nil
}

// splitTopLevel splits a comma-separated list, respecting parentheses and
// quoted identifiers.
func columnCollate(definition string) string {
	upper := asciiUpper(definition)
	index := strings.Index(upper, "COLLATE")
	if index < 0 || index > 0 && isIdentifierByte(definition[index-1]) {
		return ""
	}
	rest := strings.TrimSpace(definition[index+len("COLLATE"):])
	name, _ := parseIdentifier(rest)
	return name
}

func columnGenerated(definition string) string {
	upper := asciiUpper(definition)
	start := -1
	if index := strings.Index(upper, "GENERATED"); index >= 0 && (index == 0 || !isIdentifierByte(definition[index-1])) {
		start = index
	} else if index := strings.Index(upper, "AS"); index >= 0 && (index == 0 || !isIdentifierByte(definition[index-1])) {
		start = index
	}
	if start < 0 {
		return ""
	}
	rest := strings.TrimSpace(definition[start:])
	asIndex := strings.Index(asciiUpper(rest), "AS")
	if asIndex < 0 {
		return ""
	}
	after := strings.TrimSpace(rest[asIndex+len("AS"):])
	if !strings.HasPrefix(after, "(") {
		return ""
	}
	depth := 0
	single, double := false, false
	end := -1
	for i := 0; i < len(after); i++ {
		c := after[i]
		switch {
		case single:
			if c == '\'' {
				single = false
			}
		case double:
			if c == '"' {
				double = false
			}
		case c == '\'':
			single = true
		case c == '"':
			double = true
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return ""
	}
	expression := after[:end+1]
	remainder := strings.TrimSpace(after[end+1:])
	upperRemainder := asciiUpper(remainder)
	switch {
	case strings.HasPrefix(upperRemainder, "STORED"):
		expression += " STORED"
	case strings.HasPrefix(upperRemainder, "VIRTUAL"):
		expression += " VIRTUAL"
	}
	return rest[:asIndex] + "AS " + expression
}

func columnChecks(definition string) []string {
	upper := asciiUpper(definition)
	var checks []string
	for offset := 0; offset < len(upper); {
		index := strings.Index(upper[offset:], "CHECK")
		if index < 0 {
			break
		}
		index += offset
		if index > 0 {
			prev := upper[index-1]
			if (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				offset = index + len("CHECK")
				continue
			}
		}
		rest := strings.TrimSpace(definition[index+len("CHECK"):])
		if !strings.HasPrefix(rest, "(") {
			offset = index + len("CHECK")
			continue
		}
		depth := 0
		single, double := false, false
		end := -1
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			switch {
			case single:
				if c == '\'' {
					single = false
				}
			case double:
				if c == '"' {
					double = false
				}
			case c == '\'':
				single = true
			case c == '"':
				double = true
			case c == '(':
				depth++
			case c == ')':
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			break
		}
		checks = append(checks, "CHECK "+rest[:end+1])
		offset = index + len("CHECK") + end + 1
	}
	return checks
}

func parseReferenceSQL(definition string) *Reference {
	upper := asciiUpper(definition)
	index := strings.Index(upper, "REFERENCES")
	if index < 0 {
		return nil
	}
	after := strings.TrimSpace(definition[index+len("REFERENCES"):])
	table, remainder := parseIdentifier(after)
	if table == "" {
		return nil
	}
	reference := &Reference{Table: table, OnDelete: "NO ACTION", OnUpdate: "NO ACTION"}
	remainder = strings.TrimSpace(remainder)
	if strings.HasPrefix(remainder, "(") {
		inside := remainder[1:]
		if end := strings.IndexByte(inside, ')'); end >= 0 {
			column, _ := parseIdentifier(strings.TrimSpace(inside[:end]))
			reference.Column = column
			remainder = inside[end+1:]
		}
	}
	upper = asciiUpper(remainder)
	reference.OnDelete = referenceAction(remainder, upper, "ON DELETE")
	reference.OnUpdate = referenceAction(remainder, upper, "ON UPDATE")
	return reference
}

func referenceAction(definition, upper, keyword string) string {
	index := strings.Index(upper, keyword)
	if index < 0 {
		return "NO ACTION"
	}
	action := strings.ToUpper(strings.TrimSpace(definition[index+len(keyword):]))
	switch {
	case strings.HasPrefix(action, "SET NULL"):
		return "SET NULL"
	case strings.HasPrefix(action, "SET DEFAULT"):
		return "SET DEFAULT"
	case strings.HasPrefix(action, "CASCADE"):
		return "CASCADE"
	case strings.HasPrefix(action, "RESTRICT"):
		return "RESTRICT"
	}
	return "NO ACTION"
}

// columnDeclType extracts the declared type from a column definition, stopping
// at the first top-level constraint keyword.
func columnDeclType(definition string) string {
	depth := 0
	single, double, bracket, backtick := false, false, false, false
	for i := 0; i < len(definition); i++ {
		c := definition[i]
		switch {
		case single:
			if c == '\'' {
				single = false
			}
			continue
		case double:
			if c == '"' {
				double = false
			}
			continue
		case bracket:
			if c == ']' {
				bracket = false
			}
			continue
		case backtick:
			if c == '`' {
				backtick = false
			}
			continue
		case c == '\'':
			single = true
			continue
		case c == '"':
			double = true
			continue
		case c == '[':
			bracket = true
			continue
		case c == '`':
			backtick = true
			continue
		case c == '(':
			depth++
			continue
		case c == ')':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || i > 0 && isIdentifierByte(definition[i-1]) {
			continue
		}
		for _, keyword := range []string{"PRIMARY", "NOT", "UNIQUE", "CHECK", "DEFAULT",
			"COLLATE", "REFERENCES", "GENERATED", "CONSTRAINT", "AS"} {
			if hasWordAt(definition, i, keyword) {
				return strings.TrimSpace(definition[:i])
			}
		}
	}
	return strings.TrimSpace(definition)
}

// columnOptions extracts NOT NULL, UNIQUE and DEFAULT from a column
// definition. It only inspects top-level constraint text.
func columnOptions(definition string) (notNull, unique bool, defaultSQL string) {
	depth := 0
	single, double, bracket, backtick := false, false, false, false
	for i := 0; i < len(definition); i++ {
		c := definition[i]
		switch {
		case single:
			if c == '\'' {
				single = false
			}
			continue
		case double:
			if c == '"' {
				double = false
			}
			continue
		case bracket:
			if c == ']' {
				bracket = false
			}
			continue
		case backtick:
			if c == '`' {
				backtick = false
			}
			continue
		case c == '\'':
			single = true
			continue
		case c == '"':
			double = true
			continue
		case c == '[':
			bracket = true
			continue
		case c == '`':
			backtick = true
			continue
		case c == '(':
			depth++
			continue
		case c == ')':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || i > 0 && isIdentifierByte(definition[i-1]) {
			continue
		}
		if hasWordAt(definition, i, "UNIQUE") {
			unique = true
		}
		if hasWordAt(definition, i, "NOT") {
			next := i + len("NOT")
			for next < len(definition) && !isIdentifierByte(definition[next]) {
				next++
			}
			if hasWordAt(definition, next, "NULL") {
				notNull = true
			}
		}
		if hasWordAt(definition, i, "DEFAULT") && defaultSQL == "" {
			start := i + len("DEFAULT")
			end := defaultEnd(definition, start)
			defaultSQL = strings.TrimSpace(definition[start:end])
		}
	}
	return notNull, unique, defaultSQL
}

func defaultEnd(definition string, start int) int {
	depth := 0
	single, double, bracket, backtick := false, false, false, false
	for i := start; i < len(definition); i++ {
		c := definition[i]
		switch {
		case single:
			if c == '\'' {
				single = false
			}
			continue
		case double:
			if c == '"' {
				double = false
			}
			continue
		case bracket:
			if c == ']' {
				bracket = false
			}
			continue
		case backtick:
			if c == '`' {
				backtick = false
			}
			continue
		case c == '\'':
			single = true
			continue
		case c == '"':
			double = true
			continue
		case c == '[':
			bracket = true
			continue
		case c == '`':
			backtick = true
			continue
		case c == '(':
			depth++
			continue
		case c == ')':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || i == start || isIdentifierByte(definition[i-1]) {
			continue
		}
		for _, keyword := range []string{"PRIMARY", "NOT", "UNIQUE", "REFERENCES",
			"COLLATE", "CHECK", "GENERATED", "CONSTRAINT", "AS"} {
			if hasWordAt(definition, i, keyword) {
				return i
			}
		}
	}
	return len(definition)
}

func isIdentifierByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func hasWordAt(input string, index int, word string) bool {
	if index+len(word) > len(input) {
		return false
	}
	if !strings.EqualFold(input[index:index+len(word)], word) {
		return false
	}
	if index > 0 && isIdentifierByte(input[index-1]) {
		return false
	}
	if index+len(word) < len(input) && isIdentifierByte(input[index+len(word)]) {
		return false
	}
	return true
}

func splitTopLevel(input string) []string {
	var parts []string
	depth := 0
	start := 0
	inSingle, inDouble, inBracket, inBacktick := false, false, false, false
	for i := 0; i < len(input); i++ {
		c := input[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case inDouble:
			if c == '"' {
				inDouble = false
			}
		case inBracket:
			if c == ']' {
				inBracket = false
			}
		case inBacktick:
			if c == '`' {
				inBacktick = false
			}
		case c == '\'':
			inSingle = true
		case c == '"':
			inDouble = true
		case c == '[':
			inBracket = true
		case c == '`':
			inBacktick = true
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			parts = append(parts, input[start:i])
			start = i + 1
		}
	}
	parts = append(parts, input[start:])
	return parts
}

// parseIdentifier reads the first token of a column definition, supporting
// SQLite's four quoting styles.
func parseIdentifier(definition string) (string, string) {
	if definition == "" {
		return "", ""
	}
	switch definition[0] {
	case '"', '\'', '`':
		quote := definition[0]
		for i := 1; i < len(definition); i++ {
			if definition[i] == quote {
				return definition[1:i], definition[i+1:]
			}
		}
		return "", ""
	case '[':
		if end := strings.IndexByte(definition, ']'); end > 1 {
			return definition[1:end], definition[end+1:]
		}
		return "", ""
	}
	end := 0
	for end < len(definition) && !strings.ContainsRune(" \t\r\n(", rune(definition[end])) {
		end++
	}
	return definition[:end], definition[end:]
}

func firstWord(input string) string {
	end := 0
	for end < len(input) && !strings.ContainsRune(" \t\r\n(", rune(input[end])) {
		end++
	}
	return input[:end]
}

// asciiUpper upper-cases only ASCII letters, so that offsets found in the
// result are valid in the original even when it is not valid UTF-8.
func asciiUpper(text string) string {
	upper := []byte(text)
	for i, c := range upper {
		if c >= 'a' && c <= 'z' {
			upper[i] = c - 'a' + 'A'
		}
	}
	return string(upper)
}
