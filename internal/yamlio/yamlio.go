// Package yamlio implements the small, dependency-free YAML subset used by
// fixtures and API renderers. It supports block mappings/sequences, flow
// sequences/mappings, quoted and plain scalars, booleans, numbers, null and a
// deterministic block-style emitter.
package yamlio

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Entry is one key/value pair in an OrderedMap.
type Entry struct {
	Key   string
	Value any
}

// OrderedMap is a mapping whose keys keep insertion order when emitted.
type OrderedMap []Entry

// Marshal renders value as deterministic YAML with two-space indentation.
func Marshal(value any) ([]byte, error) {
	var builder strings.Builder
	if err := writeValue(&builder, value, 0, false); err != nil {
		return nil, err
	}
	if builder.Len() > 0 && !strings.HasSuffix(builder.String(), "\n") {
		builder.WriteByte('\n')
	}
	return []byte(builder.String()), nil
}

func writeValue(b *strings.Builder, value any, indent int, listItem bool) error {
	switch typed := value.(type) {
	case OrderedMap:
		return writeOrderedMap(b, typed, indent, listItem)
	case map[string]any:
		entries := make(OrderedMap, 0, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			entries = append(entries, Entry{Key: key, Value: typed[key]})
		}
		return writeOrderedMap(b, entries, indent, listItem)
	case []any:
		return writeList(b, typed, indent, listItem)
	case []map[string]any:
		items := make([]any, len(typed))
		for i := range typed {
			items[i] = typed[i]
		}
		return writeList(b, items, indent, listItem)
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, nil:
		b.WriteString(strings.Repeat(" ", indent))
		b.WriteString(scalar(typed))
		b.WriteByte('\n')
		return nil
	default:
		return fmt.Errorf("yamlio: unsupported value type %T", value)
	}
}

func writeOrderedMap(b *strings.Builder, entries OrderedMap, indent int, listItem bool) error {
	if len(entries) == 0 {
		b.WriteString(strings.Repeat(" ", indent))
		b.WriteString("{}\n")
		return nil
	}
	for index, entry := range entries {
		if listItem && index == 0 {
			// The caller writes the "- " prefix before invoking us.
		} else {
			b.WriteString(strings.Repeat(" ", indent))
		}
		b.WriteString(formatKey(entry.Key))
		b.WriteByte(':')
		switch entry.Value.(type) {
		case OrderedMap, map[string]any, []any, []map[string]any:
			if isCollectionEmpty(entry.Value) {
				b.WriteByte(' ')
				if _, ok := entry.Value.(OrderedMap); ok {
					b.WriteString("{}\n")
				} else if _, ok := entry.Value.(map[string]any); ok {
					b.WriteString("{}\n")
				} else {
					b.WriteString("[]\n")
				}
				continue
			}
			b.WriteByte('\n')
			if err := writeValue(b, entry.Value, indent+2, false); err != nil {
				return err
			}
		default:
			b.WriteByte(' ')
			b.WriteString(scalar(entry.Value))
			b.WriteByte('\n')
		}
	}
	return nil
}

func writeList(b *strings.Builder, values []any, indent int, listItem bool) error {
	if len(values) == 0 {
		b.WriteString(strings.Repeat(" ", indent))
		b.WriteString("[]\n")
		return nil
	}
	for _, value := range values {
		b.WriteString(strings.Repeat(" ", indent))
		b.WriteString("-")
		switch typed := value.(type) {
		case OrderedMap:
			if len(typed) == 0 {
				b.WriteString(" {}\n")
				continue
			}
			b.WriteByte(' ')
			if err := writeOrderedMap(b, typed, indent+2, true); err != nil {
				return err
			}
		case map[string]any:
			if len(typed) == 0 {
				b.WriteString(" {}\n")
				continue
			}
			b.WriteByte(' ')
			if err := writeValue(b, typed, indent+2, true); err != nil {
				return err
			}
		case []any:
			if len(typed) == 0 {
				b.WriteString(" []\n")
				continue
			}
			b.WriteByte('\n')
			if err := writeList(b, typed, indent+2, false); err != nil {
				return err
			}
		default:
			b.WriteByte(' ')
			if err := writeValue(b, typed, 0, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func isCollectionEmpty(value any) bool {
	switch typed := value.(type) {
	case OrderedMap:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case []map[string]any:
		return len(typed) == 0
	}
	return false
}

func formatKey(key string) string {
	if key == "" || needsQuotes(key) {
		return quoteString(key)
	}
	return key
}

func scalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		if typed == "" || needsQuotes(typed) {
			return quoteString(typed)
		}
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(typed)
	case int8:
		return strconv.FormatInt(int64(typed), 10)
	case int16:
		return strconv.FormatInt(int64(typed), 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint8:
		return strconv.FormatUint(uint64(typed), 10)
	case uint16:
		return strconv.FormatUint(uint64(typed), 10)
	case uint32:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case float32:
		return formatFloat(float64(typed))
	case float64:
		return formatFloat(typed)
	}
	return fmt.Sprint(value)
}

func formatFloat(value float64) string {
	if math.IsNaN(value) {
		return ".nan"
	}
	if math.IsInf(value, 1) {
		return ".inf"
	}
	if math.IsInf(value, -1) {
		return "-.inf"
	}
	text := strconv.FormatFloat(value, 'g', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		return text
	}
	return text
}

func quoteString(value string) string {
	return strconv.Quote(value)
}

func needsQuotes(value string) bool {
	if value == "" || strings.TrimSpace(value) != value {
		return true
	}
	lower := strings.ToLower(value)
	switch lower {
	case "null", "~", "true", "false", "yes", "no", "on", "off", ".nan", ".inf", "-.inf":
		return true
	}
	if _, err := strconv.ParseInt(value, 10, 64); err == nil {
		return true
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return true
	}
	if strings.ContainsAny(value, "\n\r\t\x00\"'") {
		return true
	}
	if strings.Contains(value, ": ") || strings.Contains(value, " #") || strings.HasPrefix(value, "#") {
		return true
	}
	switch value[0] {
	case '-', '?', ':', ',', '[', ']', '{', '}', '&', '*', '!', '|', '>', '%', '@', '`':
		return true
	}
	return false
}

// Unmarshal parses the supported block/flow YAML subset.
func Unmarshal(data []byte) (any, error) {
	parser := &parser{}
	for _, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			return nil, fmt.Errorf("yamlio: tabs are not allowed for indentation")
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if strings.Contains(line[:indent], "\t") {
			return nil, fmt.Errorf("yamlio: tabs are not allowed for indentation")
		}
		parser.lines = append(parser.lines, yamlLine{indent: indent, text: strings.TrimLeft(line, " ")})
	}
	if len(parser.lines) == 0 {
		return nil, nil
	}
	value, next, err := parser.parseNode(0, parser.lines[0].indent)
	if err != nil {
		return nil, err
	}
	if next != len(parser.lines) {
		return nil, fmt.Errorf("yamlio: unexpected content at line %d", next+1)
	}
	return value, nil
}

type yamlLine struct {
	indent int
	text   string
}

type parser struct {
	lines []yamlLine
	depth int
}

const maxYAMLDepth = 128

func (p *parser) parseNode(index, indent int) (any, int, error) {
	if index >= len(p.lines) {
		return nil, index, nil
	}
	if p.depth >= maxYAMLDepth {
		return nil, index, fmt.Errorf("yamlio: nesting too deep (maximum %d levels)", maxYAMLDepth)
	}
	p.depth++
	defer func() { p.depth-- }()
	line := p.lines[index]
	if line.indent < indent {
		return nil, index, nil
	}
	if strings.HasPrefix(line.text, "- ") || line.text == "-" {
		return p.parseSequence(index, line.indent)
	}
	if _, _, ok := splitMapping(line.text); ok {
		return p.parseMapping(index, line.indent)
	}
	return parseScalar(line.text), index + 1, nil
}

func (p *parser) parseSequence(index, indent int) (any, int, error) {
	out := make([]any, 0)
	for index < len(p.lines) {
		line := p.lines[index]
		if line.indent < indent {
			break
		}
		if line.indent != indent || !(strings.HasPrefix(line.text, "- ") || line.text == "-") {
			break
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line.text, "-"))
		if rest == "" {
			index++
			if index < len(p.lines) && p.lines[index].indent > indent {
				value, next, err := p.parseNode(index, p.lines[index].indent)
				if err != nil {
					return nil, index, err
				}
				out = append(out, value)
				index = next
			} else {
				out = append(out, nil)
			}
			continue
		}
		if key, raw, ok := splitMapping(rest); ok {
			entry := map[string]any{}
			value, next, err := p.parseMappingValue(raw, index, indent+2)
			if err != nil {
				return nil, index, err
			}
			entry[key] = value
			index = next
			// Continue map keys at the nested indentation.
			for index < len(p.lines) && p.lines[index].indent > indent {
				child := p.lines[index]
				if strings.HasPrefix(child.text, "- ") || child.text == "-" {
					break
				}
				childKey, childRaw, ok := splitMapping(child.text)
				if !ok {
					break
				}
				childValue, childNext, err := p.parseMappingValue(childRaw, index, child.indent+2)
				if err != nil {
					return nil, index, err
				}
				entry[childKey] = childValue
				index = childNext
			}
			out = append(out, entry)
			continue
		}
		out = append(out, parseScalar(rest))
		index++
	}
	return out, index, nil
}

func (p *parser) parseMapping(index, indent int) (any, int, error) {
	out := make(map[string]any)
	for index < len(p.lines) {
		line := p.lines[index]
		if line.indent < indent {
			break
		}
		if line.indent != indent {
			break
		}
		if strings.HasPrefix(line.text, "- ") || line.text == "-" {
			break
		}
		key, raw, ok := splitMapping(line.text)
		if !ok {
			break
		}
		value, next, err := p.parseMappingValue(raw, index, indent+2)
		if err != nil {
			return nil, index, err
		}
		out[key] = value
		index = next
	}
	return out, index, nil
}

func (p *parser) parseMappingValue(raw string, index, childIndent int) (any, int, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		return parseScalar(raw), index + 1, nil
	}
	if index+1 < len(p.lines) && p.lines[index+1].indent >= childIndent {
		value, next, err := p.parseNode(index+1, p.lines[index+1].indent)
		return value, next, err
	}
	return nil, index + 1, nil
}

func splitMapping(text string) (string, string, bool) {
	quote := byte(0)
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ':':
			if depth == 0 && (i+1 == len(text) || text[i+1] == ' ' || text[i+1] == '\t') {
				key := strings.TrimSpace(text[:i])
				if key == "" {
					return "", "", false
				}
				if unquoted, err := parseQuoted(key); err == nil {
					key = unquoted
				}
				return key, strings.TrimSpace(text[i+1:]), true
			}
		}
	}
	return "", "", false
}

func parseScalar(text string) any {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if text == "[]" {
		return []any{}
	}
	if text == "{}" {
		return map[string]any{}
	}
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		return parseFlowSequence(text[1 : len(text)-1])
	}
	if strings.HasPrefix(text, "{") && strings.HasSuffix(text, "}") {
		return parseFlowMapping(text[1 : len(text)-1])
	}
	if unquoted, err := parseQuoted(text); err == nil {
		return unquoted
	}
	switch strings.ToLower(text) {
	case "null", "~":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if number, err := strconv.ParseInt(text, 10, 64); err == nil {
		return number
	}
	if number, err := strconv.ParseFloat(text, 64); err == nil && strings.ContainsAny(text, ".eE") {
		return number
	}
	if strings.HasPrefix(text, "#") {
		return ""
	}
	return text
}

func parseQuoted(text string) (string, error) {
	if len(text) < 2 {
		return "", fmt.Errorf("not quoted")
	}
	if text[0] == '"' && text[len(text)-1] == '"' {
		return strconv.Unquote(text)
	}
	if text[0] == '\'' && text[len(text)-1] == '\'' {
		return strings.ReplaceAll(text[1:len(text)-1], "''", "'"), nil
	}
	return "", fmt.Errorf("not quoted")
}

func splitFlow(text string) []string {
	var parts []string
	start := 0
	quote := byte(0)
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(text[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(text[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func parseFlowSequence(text string) []any {
	items := splitFlow(text)
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, parseScalar(item))
	}
	return out
}

func parseFlowMapping(text string) map[string]any {
	out := make(map[string]any)
	for _, item := range splitFlow(text) {
		key, raw, ok := splitMapping(item)
		if !ok {
			continue
		}
		out[key] = parseScalar(raw)
	}
	return out
}
