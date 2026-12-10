package postgres

import (
	"encoding"
	"encoding/binary"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/db"
)

// PostgreSQL type OIDs used when decoding text results.
const (
	oidBool        = 16
	oidBytea       = 17
	oidChar        = 18
	oidName        = 19
	oidInt8        = 20
	oidInt2        = 21
	oidInt4        = 23
	oidText        = 25
	oidOID         = 26
	oidJSON        = 114
	oidFloat4      = 700
	oidFloat8      = 701
	oidUnknown     = 705
	oidBPChar      = 1042
	oidVarchar     = 1043
	oidDate        = 1082
	oidTime        = 1083
	oidTimestamp   = 1114
	oidTimestamptz = 1184
	oidInterval    = 1186
	oidNumeric     = 1700
	oidUUID        = 2950
	oidJSONB       = 3802
)

// field is one entry of a RowDescription message.
type field struct {
	name     string
	tableOID uint32
	attr     int16
	typeOID  uint32
	typeSize int16
	typeMod  int32
	format   int16
}

func parseInt16(b []byte) int16 { return int16(binary.BigEndian.Uint16(b)) }
func parseInt32(b []byte) int32 { return int32(binary.BigEndian.Uint32(b)) }

func readCString(b []byte, off int) (string, int, error) {
	for i := off; i < len(b); i++ {
		if b[i] == 0 {
			return string(b[off:i]), i + 1, nil
		}
	}
	return "", 0, fmt.Errorf("postgres: unterminated string in message")
}

func parseRowDescription(body []byte) ([]field, error) {
	if len(body) < 2 {
		return nil, fmt.Errorf("postgres: short RowDescription")
	}
	count := int(parseInt16(body))
	off := 2
	fields := make([]field, 0, count)
	for i := 0; i < count; i++ {
		name, next, err := readCString(body, off)
		if err != nil {
			return nil, err
		}
		off = next
		if off+18 > len(body) {
			return nil, fmt.Errorf("postgres: truncated RowDescription")
		}
		f := field{
			name:     name,
			tableOID: binary.BigEndian.Uint32(body[off:]),
			attr:     parseInt16(body[off+4:]),
			typeOID:  binary.BigEndian.Uint32(body[off+6:]),
			typeSize: parseInt16(body[off+10:]),
			typeMod:  parseInt32(body[off+12:]),
			format:   parseInt16(body[off+16:]),
		}
		off += 18
		fields = append(fields, f)
	}
	return fields, nil
}

func columnNames(fields []field) []string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.name
	}
	return names
}

// parseDataRow splits a DataRow payload into raw column values. A nil entry
// represents SQL NULL.
func parseDataRow(body []byte) ([][]byte, error) {
	if len(body) < 2 {
		return nil, fmt.Errorf("postgres: short DataRow")
	}
	count := int(parseInt16(body))
	off := 2
	values := make([][]byte, 0, count)
	for i := 0; i < count; i++ {
		if off+4 > len(body) {
			return nil, fmt.Errorf("postgres: truncated DataRow")
		}
		length := parseInt32(body[off:])
		off += 4
		if length == -1 {
			values = append(values, nil)
			continue
		}
		if length < 0 || off+int(length) > len(body) {
			return nil, fmt.Errorf("postgres: invalid DataRow column length %d", length)
		}
		values = append(values, body[off:off+int(length)])
		off += int(length)
	}
	return values, nil
}

func decodeRow(fields []field, raw [][]byte) ([]any, error) {
	if len(raw) != len(fields) {
		return nil, fmt.Errorf("postgres: row has %d columns, description has %d", len(raw), len(fields))
	}
	values := make([]any, len(raw))
	for i := range raw {
		v, err := decodeText(fields[i].typeOID, raw[i])
		if err != nil {
			return nil, fmt.Errorf("postgres: column %q: %w", fields[i].name, err)
		}
		values[i] = v
	}
	return values, nil
}

func decodeText(oid uint32, raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	// PostgreSQL sends everything in text format, which is universal and easy
	// to inspect. Numeric values keep their string form to avoid precision
	// loss.
	s := string(raw)
	switch oid {
	case oidBool:
		return s == "t" || s == "true", nil
	case oidInt2, oidInt4, oidInt8, oidOID:
		return strconv.ParseInt(s, 10, 64)
	case oidFloat4, oidFloat8:
		return strconv.ParseFloat(s, 64)
	case oidNumeric:
		return s, nil
	case oidBytea:
		if strings.HasPrefix(s, `\x`) {
			return decodeHex(s[2:])
		}
		return []byte(s), nil
	case oidDate:
		if s == "infinity" || s == "-infinity" {
			return s, nil
		}
		return time.Parse("2006-01-02", s)
	case oidTimestamp, oidTimestamptz:
		if s == "infinity" || s == "-infinity" {
			return s, nil
		}
		return db.ParseTime(s)
	case oidTime, oidInterval:
		return s, nil
	default:
		// text, varchar, char, uuid, json/jsonb, name, unknown and everything
		// else are returned as strings.
		return s, nil
	}
}

func decodeHex(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, fmt.Errorf("postgres: invalid bytea hex length")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		hi, ok := hexValue(s[i*2])
		if !ok {
			return nil, fmt.Errorf("postgres: invalid bytea hex digit")
		}
		lo, ok := hexValue(s[i*2+1])
		if !ok {
			return nil, fmt.Errorf("postgres: invalid bytea hex digit")
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexValue(c byte) (byte, bool) {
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

// parseErrorResponse converts an ErrorResponse payload into a *db.Error.
func parseErrorResponse(body []byte) *db.Error {
	e := &db.Error{}
	off := 0
	for off < len(body) && body[off] != 0 {
		fieldType := body[off]
		value, next, err := readCString(body, off+1)
		if err != nil {
			break
		}
		off = next
		switch fieldType {
		case 'S':
			e.Severity = value
		case 'V':
			if e.Severity == "" {
				e.Severity = value
			}
		case 'C':
			e.Code = value
		case 'M':
			e.Message = value
		case 'D':
			e.Detail = value
		case 'H':
			e.Hint = value
		case 'P':
			e.Position = value
		case 's':
			e.Schema = value
		case 't':
			e.Table = value
		case 'c':
			e.Column = value
		case 'd':
			e.DataType = value
		case 'n':
			e.Constraint = value
		}
	}
	if e.Message == "" {
		e.Message = "unknown error"
	}
	return e
}

// parseCommandTag extracts the number of affected rows from a CommandComplete
// tag such as "INSERT 0 5", "UPDATE 3", "DELETE 2" or "SELECT 10".
func parseCommandTag(tag string) int64 {
	fields := strings.Fields(tag)
	if len(fields) < 2 {
		return 0
	}
	n, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// encodeText renders a query argument in PostgreSQL's text format.
func encodeText(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		return []byte(x), nil
	case []byte:
		return x, nil
	case bool:
		if x {
			return []byte("t"), nil
		}
		return []byte("f"), nil
	case time.Time:
		return []byte(x.Format("2006-01-02 15:04:05.999999999Z07:00")), nil
	case int:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int8:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int16:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int32:
		return []byte(strconv.FormatInt(int64(x), 10)), nil
	case int64:
		return []byte(strconv.FormatInt(x, 10)), nil
	case uint:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint8:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint16:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint32:
		return []byte(strconv.FormatUint(uint64(x), 10)), nil
	case uint64:
		return []byte(strconv.FormatUint(x, 10)), nil
	case float32:
		return []byte(strconv.FormatFloat(float64(x), 'g', -1, 32)), nil
	case float64:
		return []byte(strconv.FormatFloat(x, 'g', -1, 64)), nil
	}

	if marshaler, ok := v.(encoding.TextMarshaler); ok {
		text, err := marshaler.MarshalText()
		if err != nil {
			return nil, fmt.Errorf("postgres: marshal query parameter: %w", err)
		}
		return text, nil
	}

	// Named types (type Status string, custom ids, ...) are handled by kind.
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return []byte(rv.String()), nil
	case reflect.Bool:
		if rv.Bool() {
			return []byte("t"), nil
		}
		return []byte("f"), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return []byte(strconv.FormatInt(rv.Int(), 10)), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return []byte(strconv.FormatUint(rv.Uint(), 10)), nil
	case reflect.Float32:
		return []byte(strconv.FormatFloat(rv.Float(), 'g', -1, 32)), nil
	case reflect.Float64:
		return []byte(strconv.FormatFloat(rv.Float(), 'g', -1, 64)), nil
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return rv.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("postgres: cannot encode %T as a query parameter", v)
}

// extractCommandTag strips the trailing NUL from a CommandComplete payload.
func extractCommandTag(body []byte) string {
	if n := len(body); n > 0 && body[n-1] == 0 {
		body = body[:n-1]
	}
	return string(body)
}
