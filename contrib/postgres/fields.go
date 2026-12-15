// Package postgres provides PostgreSQL-specific field value types, range types
// and helpers that work with Foundry's ORM and migrations.
package postgres

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Array is a PostgreSQL array field. The ORM encodes any slice as an array.
type Array[T any] []T

// HStore is a PostgreSQL hstore value.
type HStore map[string]string

// MarshalText implements encoding.TextMarshaler for hstore query parameters.
func (h HStore) MarshalText() ([]byte, error) {
	keys := make([]string, 0, len(h))
	for key := range h {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, quoteHStore(key)+"=>"+quoteHStore(h[key]))
	}
	return []byte(strings.Join(parts, ", ")), nil
}

// SetDatabaseValue implements database scanning for hstore results.
func (h *HStore) SetDatabaseValue(src any) error {
	if h == nil {
		return fmt.Errorf("postgres: nil HStore destination")
	}
	switch typed := src.(type) {
	case nil:
		*h = nil
		return nil
	case map[string]string:
		*h = HStore(typed)
		return nil
	case map[string]*string:
		values := make(HStore, len(typed))
		for key, value := range typed {
			if value != nil {
				values[key] = *value
			}
		}
		*h = values
		return nil
	case []byte:
		return h.SetDatabaseValue(string(typed))
	case string:
		values, err := parseHStore(typed)
		if err != nil {
			return err
		}
		*h = values
		return nil
	default:
		return fmt.Errorf("postgres: cannot scan %T into HStore", src)
	}
}

// IntRange is an integer range (int4range/int8range).
type IntRange struct {
	Lower    int64
	Upper    int64
	LowerInc bool
	UpperInc bool
	Empty    bool
}

// MarshalText renders the PostgreSQL range literal.
func (r IntRange) MarshalText() ([]byte, error) {
	if r.Empty {
		return []byte("empty"), nil
	}
	left, right := "(", ")"
	if r.LowerInc {
		left = "["
	}
	if r.UpperInc {
		right = "]"
	}
	return []byte(fmt.Sprintf("%s%d,%d%s", left, r.Lower, r.Upper, right)), nil
}

// SetDatabaseValue parses a PostgreSQL range result.
func (r *IntRange) SetDatabaseValue(src any) error {
	if r == nil {
		return fmt.Errorf("postgres: nil range destination")
	}
	text := ""
	switch typed := src.(type) {
	case nil:
		*r = IntRange{Empty: true}
		return nil
	case string:
		text = typed
	case []byte:
		text = string(typed)
	default:
		return fmt.Errorf("postgres: cannot scan %T into IntRange", src)
	}
	parsed, err := parseIntRange(text)
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}

// DateTimeRange is a timestamp/timestamptz range.
type DateTimeRange struct {
	Lower    time.Time
	Upper    time.Time
	LowerInc bool
	UpperInc bool
	Empty    bool
}

// MarshalText renders the PostgreSQL range literal.
func (r DateTimeRange) MarshalText() ([]byte, error) {
	if r.Empty {
		return []byte("empty"), nil
	}
	left, right := "(", ")"
	if r.LowerInc {
		left = "["
	}
	if r.UpperInc {
		right = "]"
	}
	format := func(value time.Time) string {
		return value.UTC().Format("2006-01-02 15:04:05.999999999Z07:00")
	}
	return []byte(fmt.Sprintf("%s%s,%s%s", left, format(r.Lower), format(r.Upper), right)), nil
}

// SetDatabaseValue parses a PostgreSQL timestamp range result.
func (r *DateTimeRange) SetDatabaseValue(src any) error {
	if r == nil {
		return fmt.Errorf("postgres: nil range destination")
	}
	text := ""
	switch typed := src.(type) {
	case nil:
		*r = DateTimeRange{Empty: true}
		return nil
	case string:
		text = typed
	case []byte:
		text = string(typed)
	default:
		return fmt.Errorf("postgres: cannot scan %T into DateTimeRange", src)
	}
	parsed, err := parseDateTimeRange(text)
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}

func quoteHStore(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return `"` + value + `"`
}

func parseHStore(text string) (HStore, error) {
	values := HStore{}
	index := 0
	for index < len(text) {
		for index < len(text) && (text[index] == ' ' || text[index] == ',') {
			index++
		}
		if index >= len(text) {
			break
		}
		key, next, err := hstoreString(text, index)
		if err != nil {
			return nil, err
		}
		index = next
		for index < len(text) && text[index] == ' ' {
			index++
		}
		if index+1 >= len(text) || text[index] != '=' || text[index+1] != '>' {
			return nil, fmt.Errorf("postgres: malformed hstore value")
		}
		index += 2
		value, next, err := hstoreString(text, index)
		if err != nil {
			return nil, err
		}
		values[key] = value
		index = next
	}
	return values, nil
}

func hstoreString(text string, index int) (string, int, error) {
	if index >= len(text) || text[index] != '"' {
		return "", index, fmt.Errorf("postgres: malformed hstore string")
	}
	index++
	var builder strings.Builder
	for index < len(text) {
		switch text[index] {
		case '\\':
			index++
			if index < len(text) {
				builder.WriteByte(text[index])
				index++
			}
		case '"':
			return builder.String(), index + 1, nil
		default:
			builder.WriteByte(text[index])
			index++
		}
	}
	return "", index, fmt.Errorf("postgres: unterminated hstore string")
}

func parseIntRange(text string) (IntRange, error) {
	text = strings.TrimSpace(text)
	if strings.EqualFold(text, "empty") {
		return IntRange{Empty: true}, nil
	}
	if len(text) < 2 || (text[0] != '[' && text[0] != '(') || (text[len(text)-1] != ']' && text[len(text)-1] != ')') {
		return IntRange{}, fmt.Errorf("postgres: malformed integer range")
	}
	result := IntRange{LowerInc: text[0] == '[', UpperInc: text[len(text)-1] == ']'}
	body := text[1 : len(text)-1]
	parts := strings.Split(body, ",")
	if len(parts) != 2 {
		return IntRange{}, fmt.Errorf("postgres: malformed integer range")
	}
	parse := func(value string) (int64, error) {
		value = strings.TrimSpace(value)
		if value == "" {
			return 0, nil
		}
		return strconv.ParseInt(value, 10, 64)
	}
	lower, err := parse(parts[0])
	if err != nil {
		return IntRange{}, err
	}
	upper, err := parse(parts[1])
	if err != nil {
		return IntRange{}, err
	}
	result.Lower, result.Upper = lower, upper
	return result, nil
}

func parseDateTimeRange(text string) (DateTimeRange, error) {
	text = strings.TrimSpace(text)
	if strings.EqualFold(text, "empty") {
		return DateTimeRange{Empty: true}, nil
	}
	if len(text) < 2 || (text[0] != '[' && text[0] != '(') || (text[len(text)-1] != ']' && text[len(text)-1] != ')') {
		return DateTimeRange{}, fmt.Errorf("postgres: malformed timestamp range")
	}
	result := DateTimeRange{LowerInc: text[0] == '[', UpperInc: text[len(text)-1] == ']'}
	body := text[1 : len(text)-1]
	parts := strings.Split(body, ",")
	if len(parts) != 2 {
		return DateTimeRange{}, fmt.Errorf("postgres: malformed timestamp range")
	}
	parse := func(value string) (time.Time, error) {
		value = strings.Trim(strings.TrimSpace(value), `"`)
		for _, layout := range []string{
			"2006-01-02 15:04:05.999999999Z07:00",
			"2006-01-02 15:04:05.999999999Z07",
			"2006-01-02 15:04:05Z07:00",
			"2006-01-02 15:04:05Z07",
			time.RFC3339Nano,
			"2006-01-02 15:04:05",
		} {
			if parsed, err := time.Parse(layout, value); err == nil {
				return parsed, nil
			}
		}
		return time.Time{}, fmt.Errorf("postgres: invalid timestamp %q", value)
	}
	lower, err := parse(parts[0])
	if err != nil {
		return DateTimeRange{}, err
	}
	upper, err := parse(parts[1])
	if err != nil {
		return DateTimeRange{}, err
	}
	result.Lower, result.Upper = lower, upper
	return result, nil
}
