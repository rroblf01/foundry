package templates

import (
	"fmt"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func applyFilter(value any, call filterCall, state *renderState, ctx *context) (any, error) {
	args := make([]any, len(call.args))
	for i, arg := range call.args {
		evaluated, err := eval(arg, state, ctx)
		if err != nil {
			return nil, err
		}
		args[i] = evaluated
	}
	text := func() string {
		if value == nil {
			return ""
		}
		if safe, ok := value.(safeString); ok {
			return string(safe)
		}
		return fmt.Sprint(value)
	}

	switch call.name {
	case "safe":
		return safeString(text()), nil
	case "escape", "force_escape":
		return safeString(escapeHTML(text())), nil
	case "upper":
		return strings.ToUpper(text()), nil
	case "lower":
		return strings.ToLower(text()), nil
	case "title":
		return titleCase(text()), nil
	case "capfirst":
		runes := []rune(text())
		if len(runes) == 0 {
			return "", nil
		}
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes), nil
	case "length":
		return valueLength(value), nil
	case "default":
		if !truthy(value) && len(args) > 0 {
			return args[0], nil
		}
		return value, nil
	case "default_if_none":
		if value == nil && len(args) > 0 {
			return args[0], nil
		}
		return value, nil
	case "join":
		separator := " "
		if len(args) > 0 {
			separator = fmt.Sprint(args[0])
		}
		return joinValue(value, separator), nil
	case "first":
		return elementAt(value, 0), nil
	case "last":
		return elementAt(value, -1), nil
	case "truncatechars":
		if len(args) == 0 {
			return text(), nil
		}
		limit, _ := strconv.Atoi(fmt.Sprint(args[0]))
		runes := []rune(text())
		if limit <= 0 || len(runes) <= limit {
			return string(runes), nil
		}
		if limit <= 3 {
			return string(runes[:limit]), nil
		}
		return string(runes[:limit-3]) + "...", nil
	case "truncatewords":
		if len(args) == 0 {
			return text(), nil
		}
		limit, _ := strconv.Atoi(fmt.Sprint(args[0]))
		words := strings.Fields(text())
		if limit <= 0 || len(words) <= limit {
			return strings.Join(words, " "), nil
		}
		return strings.Join(words[:limit], " ") + " ...", nil
	case "wordcount":
		return len(strings.Fields(text())), nil
	case "add":
		if len(args) == 0 {
			return value, nil
		}
		left, ok1 := number(value)
		right, ok2 := number(args[0])
		if ok1 && ok2 {
			return int64(left) + int64(right), nil
		}
		return fmt.Sprint(text(), args[0]), nil
	case "yesno":
		yes, no, maybe := "yes", "no", "maybe"
		if len(args) > 0 {
			parts := strings.Split(fmt.Sprint(args[0]), ",")
			if len(parts) > 0 {
				yes = parts[0]
			}
			if len(parts) > 1 {
				no = parts[1]
			}
			if len(parts) > 2 {
				maybe = parts[2]
			}
		}
		if value == nil {
			return maybe, nil
		}
		if truthy(value) {
			return yes, nil
		}
		return no, nil
	case "linebreaksbr":
		return safeString(strings.ReplaceAll(escapeHTML(text()), "\n", "<br>")), nil
	case "date":
		layout := "2006-01-02"
		if len(args) > 0 {
			layout = djangoDateFormat(fmt.Sprint(args[0]))
		}
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		return stamp.Format(layout), nil
	case "time":
		layout := "15:04:05"
		if len(args) > 0 {
			layout = djangoDateFormat(fmt.Sprint(args[0]))
		}
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		return stamp.Format(layout), nil
	case "floatformat":
		numberValue, ok := number(value)
		if !ok {
			return "", nil
		}
		if len(args) == 0 {
			rounded := math.Round(numberValue*10) / 10
			return strconv.FormatFloat(rounded, 'f', -1, 64), nil
		}
		precision, _ := strconv.Atoi(fmt.Sprint(args[0]))
		if precision < 0 {
			return strconv.FormatFloat(numberValue, 'f', -1, 64), nil
		}
		return strconv.FormatFloat(numberValue, 'f', precision, 64), nil
	case "urlencode":
		return url.QueryEscape(text()), nil
	case "cut":
		if len(args) == 0 {
			return text(), nil
		}
		return strings.ReplaceAll(text(), fmt.Sprint(args[0]), ""), nil
	case "pluralize":
		suffix := "s"
		if len(args) > 0 {
			suffix = fmt.Sprint(args[0])
			if parts := strings.Split(suffix, ","); len(parts) > 1 && numberIsOne(value) {
				suffix = parts[0]
			} else if len(parts) > 1 {
				suffix = parts[1]
			}
		}
		if numberIsOne(value) {
			return "", nil
		}
		return suffix, nil
	}
	return nil, fmt.Errorf("unknown filter %q", call.name)
}

func titleCase(text string) string {
	var builder strings.Builder
	newWord := true
	for _, r := range text {
		if unicode.IsSpace(r) {
			newWord = true
			builder.WriteRune(r)
			continue
		}
		if newWord {
			builder.WriteRune(unicode.ToUpper(r))
			newWord = false
		} else {
			builder.WriteRune(unicode.ToLower(r))
		}
	}
	return builder.String()
}

func valueLength(value any) int {
	if value == nil {
		return 0
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return 0
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.String:
		return len([]rune(rv.String()))
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len()
	}
	return len(fmt.Sprint(value))
}

func joinValue(value any, separator string) string {
	if value == nil {
		return ""
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return ""
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return fmt.Sprint(value)
	}
	parts := make([]string, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		parts[i] = fmt.Sprint(rv.Index(i).Interface())
	}
	return strings.Join(parts, separator)
}

func elementAt(value any, index int) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	if index < 0 {
		index = rv.Len() - 1
	}
	if index >= 0 && index < rv.Len() {
		return rv.Index(index).Interface()
	}
	return nil
}

func numberIsOne(value any) bool {
	if n, ok := number(value); ok {
		return n == 1
	}
	if text, ok := value.(string); ok {
		return text == "1"
	}
	return false
}

func asTime(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		layouts := []string{
			"2006-01-02 15:04:05.999999999Z07:00",
			"2006-01-02 15:04:05.999999999",
			time.RFC3339Nano,
			"2006-01-02 15:04:05",
			"2006-01-02",
		}
		for _, layout := range layouts {
			if parsed, err := time.Parse(layout, typed); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

func djangoDateFormat(format string) string {
	replacements := map[rune]string{
		'Y': "2006", 'y': "06",
		'm': "01", 'n': "1",
		'd': "02", 'j': "2",
		'H': "15", 'G': "15",
		'i': "04", 's': "05",
		'M': "Jan", 'F': "January", 'b': "jan",
		'D': "Mon", 'l': "Monday",
		'a': "pm", 'A': "PM",
		'T': "MST",
	}
	var builder strings.Builder
	escaped := false
	for _, r := range format {
		if escaped {
			builder.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if replacement, ok := replacements[r]; ok {
			builder.WriteString(replacement)
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}
