package templates

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rroblf01/foundry/v3/formats"
	"github.com/rroblf01/foundry/v3/timezone"
)

var emptyFilterArgs = []any{}

func applyFilter(value any, call filterCall, state *renderState, ctx *context) (any, error) {
	args := emptyFilterArgs
	if len(call.args) > 0 {
		args = make([]any, len(call.args))
		for i, arg := range call.args {
			evaluated, err := eval(arg, state, ctx)
			if err != nil {
				return nil, err
			}
			args[i] = evaluated
		}
	}
	lowerName := call.lower
	if lowerName == "" {
		lowerName = strings.ToLower(call.name)
	}
	if state.filters != nil {
		if custom, ok := state.filters[lowerName]; ok {
			return custom(value, args)
		}
	}
	if custom, ok := state.engine.customFilterLower(lowerName); ok {
		return custom(value, args)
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
	case "trans", "translate":
		return state.gettext("", text()), nil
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
		// With items already marked safe (safeseq, escapeseq) the result is
		// safe too and only the other items are escaped.
		if items := listValues(value); hasSafe(items) {
			parts := make([]string, len(items))
			for i, item := range items {
				if safe, ok := item.(safeString); ok {
					parts[i] = string(safe)
				} else {
					parts[i] = escapeHTML(fmt.Sprint(item))
				}
			}
			return safeString(strings.Join(parts, escapeHTML(separator))), nil
		}
		return joinValue(value, separator), nil
	case "first":
		return elementAt(stringItems(value), 0), nil
	case "last":
		return elementAt(stringItems(value), -1), nil
	case "truncatechars":
		if len(args) == 0 {
			return text(), nil
		}
		limit, _ := strconv.Atoi(fmt.Sprint(args[0]))
		runes := []rune(text())
		if limit <= 0 || len(runes) <= limit {
			return string(runes), nil
		}
		// As in Django, the ellipsis counts towards the limit.
		return string(runes[:limit-1]) + "…", nil
	case "truncatewords":
		if len(args) == 0 {
			return text(), nil
		}
		limit, _ := strconv.Atoi(fmt.Sprint(args[0]))
		words := strings.Fields(text())
		if limit <= 0 || len(words) <= limit {
			return strings.Join(words, " "), nil
		}
		return strings.Join(words[:limit], " ") + " …", nil
	case "wordcount":
		return len(strings.Fields(text())), nil
	case "add":
		if len(args) == 0 {
			return value, nil
		}
		left, ok1 := addend(value)
		right, ok2 := addend(args[0])
		if ok1 && ok2 {
			return left + right, nil
		}
		if isSequence(value) && isSequence(args[0]) {
			return append(listValues(value), listValues(args[0])...), nil
		}
		return text() + fmt.Sprint(args[0]), nil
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
		// With only two choices None counts as "no".
		if value == nil && (len(args) == 0 || strings.Count(fmt.Sprint(args[0]), ",") >= 2) {
			return maybe, nil
		}
		if truthy(value) {
			return yes, nil
		}
		return no, nil
	case "linebreaksbr":
		return safeString(strings.ReplaceAll(escapeUnlessSafe(value, text()), "\n", "<br>")), nil
	case "date", "time":
		stamp, ok := asTime(value)
		if !ok || stamp.IsZero() {
			return "", nil
		}
		if _, fixed := value.(zonedTime); !fixed {
			stamp = state.localTime(stamp)
		}
		pattern := ""
		if len(args) > 0 {
			pattern = fmt.Sprint(args[0])
		}
		if pattern == "" {
			pattern = "DATE_FORMAT"
			if call.name == "time" {
				pattern = "TIME_FORMAT"
			}
		}
		return formats.FormatValue(stamp, pattern, state.locale()), nil
	case "localtime":
		stamp, ok := asTime(value)
		if !ok {
			return value, nil
		}
		return zonedTime{timezone.TemplateLocaltimeIn(stamp, state.location())}, nil
	case "utc", "timezone":
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		location := time.UTC
		if call.name == "timezone" {
			var argument any
			if len(args) > 0 {
				argument = args[0]
			}
			parsed, err := parseLocation(argument)
			if err != nil {
				return "", nil
			}
			location = parsed
		}
		if timezone.IsDateOnly(stamp) || timezone.IsTimeOnly(stamp) {
			return zonedTime{stamp}, nil
		}
		return zonedTime{stamp.In(location)}, nil
	case "localize":
		if result, ok := state.localizedText(value); ok {
			return result, nil
		}
		return value, nil
	case "unlocalize":
		switch typed := value.(type) {
		case time.Time:
			return plainTime(state.localTime(typed)), nil
		case zonedTime:
			return plainTime(typed.Time), nil
		}
		if _, ok := number(value); ok {
			var buffer strings.Builder
			if err := writeValue(&buffer, value, false); err != nil {
				return nil, err
			}
			return buffer.String(), nil
		}
		return value, nil
	case "floatformat":
		numberValue, ok := number(value)
		if !ok {
			parsed, err := strconv.ParseFloat(strings.TrimSpace(text()), 64)
			if err != nil {
				return "", nil
			}
			numberValue = parsed
		}
		// A negative precision, -1 by default, drops a zero fraction. The
		// "g" suffix groups thousands and "u" disables localization.
		precision, grouping, argument := -1, false, ""
		if len(args) > 0 {
			argument = fmt.Sprint(args[0])
			number := strings.TrimRight(argument, "gu")
			grouping = strings.Contains(argument[len(number):], "g")
			if parsed, err := strconv.Atoi(number); err == nil {
				precision = parsed
			}
		}
		digits := precision
		if precision < 0 {
			digits = -precision
		}
		out := strconv.FormatFloat(numberValue, 'f', digits, 64)
		if whole, fraction, found := strings.Cut(out, "."); precision < 0 && found && strings.Trim(fraction, "0") == "" {
			out = whole
		}
		if strings.HasSuffix(argument, "u") || (state.localize == localizeOff && !grouping) {
			return out, nil
		}
		decimals := 0
		if _, fraction, found := strings.Cut(out, "."); found {
			decimals = len(fraction)
		}
		rounded, err := strconv.ParseFloat(out, 64)
		if err != nil {
			return out, nil
		}
		return formats.NumberFormat(rounded, decimals, grouping, state.locale()), nil
	case "urlencode":
		// As in Django, "/" is kept unless the argument says otherwise and a
		// space is %20, so the result is also usable in a path.
		safe := "/"
		if len(args) > 0 {
			safe = fmt.Sprint(args[0])
		}
		return urlEncode(text(), safe), nil
	case "cut":
		if len(args) == 0 {
			return text(), nil
		}
		return strings.ReplaceAll(text(), fmt.Sprint(args[0]), ""), nil
	case "pluralize":
		if rv := reflect.Indirect(reflect.ValueOf(value)); rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array || rv.Kind() == reflect.Map) {
			value = rv.Len()
		}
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
	case "addslashes":
		textValue := text()
		textValue = strings.ReplaceAll(textValue, "\\", "\\\\")
		textValue = strings.ReplaceAll(textValue, "\"", "\\\"")
		textValue = strings.ReplaceAll(textValue, "'", "\\'")
		return textValue, nil
	case "center":
		width := intArg(args, 0)
		runes := []rune(text())
		if width <= len(runes) {
			return string(runes), nil
		}
		left := (width - len(runes)) / 2
		right := width - len(runes) - left
		return strings.Repeat(" ", left) + string(runes) + strings.Repeat(" ", right), nil
	case "ljust":
		width := intArg(args, 0)
		runes := []rune(text())
		if width <= len(runes) {
			return string(runes), nil
		}
		return string(runes) + strings.Repeat(" ", width-len(runes)), nil
	case "rjust":
		width := intArg(args, 0)
		runes := []rune(text())
		if width <= len(runes) {
			return string(runes), nil
		}
		return strings.Repeat(" ", width-len(runes)) + string(runes), nil
	case "dictsort", "dictsortreversed":
		key := ""
		if len(args) > 0 {
			key = fmt.Sprint(args[0])
		}
		return dictSort(value, key, call.name == "dictsortreversed"), nil
	case "divisibleby":
		if len(args) == 0 {
			return false, nil
		}
		left, ok1 := number(value)
		right, ok2 := number(args[0])
		if !ok1 || !ok2 || right == 0 {
			return false, nil
		}
		return math.Mod(left, right) == 0, nil
	case "escapejs":
		encoded, _ := json.Marshal(text())
		return strings.Trim(string(encoded), `"`), nil
	case "filesizeformat":
		bytesValue, ok := number(value)
		if !ok {
			return text(), nil
		}
		return formatFileSize(bytesValue), nil
	case "get_digit":
		if len(args) == 0 {
			return "", nil
		}
		position := intArg(args, 0)
		digits := fmt.Sprint(value)
		if position < 1 {
			position = 1
		}
		if position > len(digits) {
			return "0", nil
		}
		return string(digits[len(digits)-position]), nil
	case "json_script":
		elementID := ""
		if len(args) > 0 {
			elementID = fmt.Sprint(args[0])
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		encoded = []byte(strings.ReplaceAll(strings.ReplaceAll(string(encoded), "<", "\\u003c"), ">", "\\u003e"))
		return safeString(`<script id="` + escapeHTML(elementID) + `" type="application/json">` + string(encoded) + `</script>`), nil
	case "linebreaks":
		escaped := escapeUnlessSafe(value, text())
		paragraphs := regexp.MustCompile(`\r?\n\s*\r?\n`).Split(escaped, -1)
		for i := range paragraphs {
			paragraphs[i] = "<p>" + strings.ReplaceAll(paragraphs[i], "\n", "<br>") + "</p>"
		}
		return safeString(strings.Join(paragraphs, "\n\n")), nil
	case "linenumbers":
		lines := strings.Split(text(), "\n")
		for i := range lines {
			lines[i] = fmt.Sprintf("%d. %s", i+1, lines[i])
		}
		return strings.Join(lines, "\n"), nil
	case "make_list":
		if value == nil {
			return []string{}, nil
		}
		runes := []rune(fmt.Sprint(value))
		out := make([]string, len(runes))
		for i, r := range runes {
			out[i] = string(r)
		}
		return out, nil
	case "phone2numeric":
		return phone2numeric(text()), nil
	case "pprint":
		return fmt.Sprintf("%#v", value), nil
	case "safeseq":
		items := listValues(value)
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = safeString(fmt.Sprint(item))
		}
		return out, nil
	case "escapeseq":
		items := listValues(value)
		out := make([]any, len(items))
		for i, item := range items {
			if safe, ok := item.(safeString); ok {
				out[i] = safe
				continue
			}
			out[i] = safeString(escapeHTML(fmt.Sprint(item)))
		}
		return out, nil
	case "iriencode":
		return iriEncode(text()), nil
	case "random":
		items := listValues(stringItems(value))
		if len(items) == 0 {
			return nil, nil
		}
		return items[rand.IntN(len(items))], nil
	case "unordered_list":
		return safeString(unorderedList(listValues(value), 1)), nil
	case "slice":
		if len(args) == 0 {
			return value, nil
		}
		return sliceValue(value, fmt.Sprint(args[0])), nil
	case "slugify":
		return slugify(text()), nil
	case "stringformat":
		format := "%s"
		if len(args) > 0 {
			format = fmt.Sprint(args[0])
			if !strings.Contains(format, "%") {
				format = "%" + format
			}
			if strings.Contains(format, "%(") {
				format = "%s"
			}
		}
		// Integer verbs accept the floats that JSON and aggregates produce.
		if n, ok := value.(float64); ok && strings.HasSuffix(format, "d") && n == math.Trunc(n) {
			return fmt.Sprintf(format, int64(n)), nil
		}
		return fmt.Sprintf(format, value), nil
	case "striptags":
		return stripTags(text()), nil
	case "timesince", "timeuntil":
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		now := time.Now()
		if len(args) > 0 {
			if reference, ok := asTime(args[0]); ok {
				now = reference
			}
		}
		delta := now.Sub(stamp)
		if call.name == "timeuntil" {
			delta = -delta
		}
		if delta < 0 {
			delta = -delta
		}
		return humanDuration(delta), nil
	case "truncatechars_html":
		if len(args) == 0 {
			return text(), nil
		}
		out := truncateHTML(text(), intArg(args, 0), false)
		// Only input already marked safe stays unescaped.
		if _, safe := value.(safeString); safe {
			return safeString(out), nil
		}
		return out, nil
	case "truncatewords_html":
		if len(args) == 0 {
			return text(), nil
		}
		out := truncateHTML(text(), intArg(args, 0), true)
		// Only input already marked safe stays unescaped.
		if _, safe := value.(safeString); safe {
			return safeString(out), nil
		}
		return out, nil
	case "urlize", "urlizetrunc":
		limit := 0
		if call.name == "urlizetrunc" && len(args) > 0 {
			limit = intArg(args, 0)
		}
		return safeString(urlize(text(), limit)), nil
	case "wordwrap":
		width := intArg(args, 0)
		if width <= 0 {
			return text(), nil
		}
		return wordWrap(text(), width), nil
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
	if items, ok := value.(sequencer); ok {
		return len(items.TemplateItems())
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

// stringItems turns a string into its characters, so that first, last and
// random treat it as the sequence it is in Django.
func stringItems(value any) any {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.String {
		return value
	}
	return iterable(value)
}

// addend converts a value for the add filter: numbers are truncated to
// integers and strings must hold an integer.
func addend(value any) (int64, bool) {
	if n, ok := number(value); ok {
		return int64(n), true
	}
	if rv := reflect.ValueOf(value); rv.Kind() == reflect.String {
		n, err := strconv.ParseInt(strings.TrimSpace(rv.String()), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func urlEncode(text, safe string) string {
	encoded := strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	for _, c := range []byte(safe) {
		if c != '%' {
			encoded = strings.ReplaceAll(encoded, fmt.Sprintf("%%%02X", c), string([]byte{c}))
		}
	}
	return encoded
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
	case zonedTime:
		return typed.Time, true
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

func intArg(args []any, index int) int {
	if index >= len(args) {
		return 0
	}
	if value, ok := number(args[index]); ok {
		return int(value)
	}
	parsed, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(args[index])))
	return parsed
}

func formatFileSize(bytes float64) string {
	units := []string{"bytes", "KB", "MB", "GB", "TB", "PB"}
	if math.Abs(bytes) < 1024 {
		return fmt.Sprintf("%.0f bytes", bytes)
	}
	value := bytes
	unit := 0
	for math.Abs(value) >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func dictSort(value any, key string, reverse bool) []any {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		return listValues(value)
	}
	items := listValues(value)
	sort.SliceStable(items, func(i, j int) bool {
		left := sortAttribute(items[i], key)
		right := sortAttribute(items[j], key)
		comparison := strings.Compare(fmt.Sprint(left), fmt.Sprint(right))
		if reverse {
			return comparison > 0
		}
		return comparison < 0
	})
	return items
}

func sortAttribute(item any, key string) any {
	rv := reflect.ValueOf(item)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() == reflect.String {
			result := rv.MapIndex(reflect.ValueOf(key).Convert(rv.Type().Key()))
			if result.IsValid() && result.CanInterface() {
				return result.Interface()
			}
		}
	case reflect.Struct:
		field := rv.FieldByName(key)
		if field.IsValid() && field.CanInterface() {
			return field.Interface()
		}
	}
	return nil
}

func listValues(value any) []any {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		return nil
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

// sliceBounds applies Python slice rules ("2:", ":-1", "-2:", "3") to a
// sequence of the given length.
func sliceBounds(spec string, length int) (int, int) {
	first, second, ranged := strings.Cut(spec, ":")
	if !ranged {
		first, second = "", first
	}
	bound := func(text string, fallback int) int {
		index, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return fallback
		}
		if index < 0 {
			index += length
		}
		return min(max(index, 0), length)
	}
	start, end := bound(first, 0), bound(second, length)
	return min(start, end), end
}

func sliceValue(value any, spec string) any {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch {
	case rv.IsValid() && rv.Kind() == reflect.String:
		runes := []rune(rv.String())
		start, end := sliceBounds(spec, len(runes))
		return string(runes[start:end])
	case rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array):
		start, end := sliceBounds(spec, rv.Len())
		out := make([]any, 0, end-start)
		for i := start; i < end; i++ {
			out = append(out, rv.Index(i).Interface())
		}
		return out
	}
	return value
}

// accentFolds maps accented Latin letters to ASCII, standing in for the NFKD
// decomposition Django relies on.
var accentFolds = func() map[rune]rune {
	folds := make(map[rune]rune)
	for base, accented := range map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ď", 'e': "èéêëēĕėęě", 'g': "ĝğġģ",
		'h': "ĥ", 'i': "ìíîïĩīĭį", 'j': "ĵ", 'k': "ķ", 'l': "ĺļľ", 'n': "ñńņň",
		'o': "òóôõöōŏő", 'r': "ŕŗř", 's': "śŝşš", 't': "ţť", 'u': "ùúûüũūŭůűų",
		'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž",
	} {
		for _, r := range accented {
			folds[r] = base
		}
	}
	return folds
}()

// slugify follows Django: ASCII letters, digits and underscores are kept, runs
// of spaces and hyphens become one hyphen and everything else is dropped.
func slugify(text string) string {
	var builder strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		if folded, ok := accentFolds[r]; ok {
			r = folded
		}
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_':
			if dash && builder.Len() > 0 {
				builder.WriteByte('-')
			}
			dash = false
			builder.WriteRune(r)
		case unicode.IsSpace(r) || r == '-':
			dash = true
		}
	}
	return strings.Trim(builder.String(), "-_")
}

func stripTags(text string) string {
	re := regexp.MustCompile(`<[^>]*>`)
	return re.ReplaceAllString(text, "")
}

func humanDuration(duration time.Duration) string {
	minutes := int(duration.Minutes())
	if minutes < 1 {
		return "0 minutes"
	}
	units := []struct {
		name   string
		amount int
	}{
		{"year", 525600}, {"month", 43800}, {"week", 10080},
		{"day", 1440}, {"hour", 60}, {"minute", 1},
	}
	var parts []string
	remaining := minutes
	for _, unit := range units {
		count := remaining / unit.amount
		if count == 0 {
			continue
		}
		remaining %= unit.amount
		label := unit.name
		if count != 1 {
			label += "s"
		}
		parts = append(parts, fmt.Sprintf("%d %s", count, label))
		if len(parts) == 2 {
			break
		}
	}
	return strings.Join(parts, ", ")
}

// htmlToken matches, in order: comments, tags, character references and any
// other single rune. An unterminated "<" is ordinary text.
var htmlToken = regexp.MustCompile(`(?s)<!--.*?-->|</?[A-Za-z!][^<>]*>|&(?:#[0-9]+|#[xX][0-9A-Fa-f]+|[A-Za-z][A-Za-z0-9]*);|.`)

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "source": true,
	"track": true, "wbr": true,
}

// truncateHTML shortens the visible text of an HTML fragment, keeping the
// markup and closing whatever is left open. As in Django, the ellipsis counts
// towards a character limit.
func truncateHTML(text string, limit int, words bool) string {
	if limit <= 0 {
		return ""
	}
	tokens := htmlToken.FindAllString(text, -1)
	isTag := func(token string) bool { return len(token) > 1 && token[0] == '<' }
	isSpace := func(token string) bool { return strings.TrimSpace(token) == "" }

	total, inWord := 0, false
	for _, token := range tokens {
		switch {
		case isTag(token):
		case !words:
			total++
		case isSpace(token):
			inWord = false
		case !inWord:
			inWord = true
			total++
		}
	}
	if total <= limit {
		return text
	}

	// last is the index of the final visible token that fits.
	last, count, inWord := -1, 0, false
	for i, token := range tokens {
		if isTag(token) {
			continue
		}
		if words {
			if isSpace(token) {
				inWord = false
				continue
			}
			if !inWord {
				if count == limit {
					break
				}
				inWord = true
				count++
			}
		} else {
			if count == limit-1 {
				break
			}
			count++
		}
		last = i
	}

	var out strings.Builder
	var open []string
	for _, token := range tokens[:last+1] {
		out.WriteString(token)
		if !isTag(token) || strings.HasPrefix(token, "<!") {
			continue
		}
		name := strings.ToLower(strings.TrimLeft(token, "</"))
		if end := strings.IndexAny(name, " \t\r\n/>"); end >= 0 {
			name = name[:end]
		}
		switch {
		case token[1] == '/':
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == name {
					open = open[:i]
					break
				}
			}
		case !voidElements[name] && !strings.HasSuffix(token, "/>"):
			open = append(open, name)
		}
	}
	out.WriteString("…")
	for i := len(open) - 1; i >= 0; i-- {
		out.WriteString("</" + open[i] + ">")
	}
	return out.String()
}

var urlizePattern = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"']+|[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)

// urlize links web addresses and e-mail addresses in plain text, leaving
// trailing punctuation outside the link.
func urlize(text string, limit int) string {
	var out strings.Builder
	last := 0
	for _, span := range urlizePattern.FindAllStringIndex(text, -1) {
		match := strings.TrimRight(text[span[0]:span[1]], ".,:;!?")
		for strings.HasSuffix(match, ")") && strings.Count(match, "(") < strings.Count(match, ")") {
			match = strings.TrimRight(match[:len(match)-1], ".,:;!?")
		}
		href := match
		switch lower := strings.ToLower(match); {
		case strings.HasPrefix(lower, "www."):
			href = "http://" + match
		case !strings.Contains(lower, "://"):
			href = "mailto:" + match
		}
		label := []rune(match)
		if limit > 0 && len(label) > limit {
			label = append(label[:limit-1], '…')
		}
		out.WriteString(escapeHTML(text[last:span[0]]))
		out.WriteString(`<a href="` + escapeHTML(href) + `">` + escapeHTML(string(label)) + `</a>`)
		last = span[0] + len(match)
	}
	out.WriteString(escapeHTML(text[last:]))
	return out.String()
}

func wordWrap(text string, width int) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}
	var lines []string
	current := words[0]
	for _, word := range words[1:] {
		if len([]rune(current))+1+len([]rune(word)) > width {
			lines = append(lines, current)
			current = word
		} else {
			current += " " + word
		}
	}
	lines = append(lines, current)
	return strings.Join(lines, "\n")
}

func phone2numeric(text string) string {
	var builder strings.Builder
	for _, r := range strings.ToUpper(text) {
		if r >= 'A' && r <= 'Z' {
			builder.WriteByte("22233344455566677778889999"[r-'A'])
		} else {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// iriEncode percent-encodes the bytes that are not allowed in an IRI, keeping
// reserved characters and existing escapes.
func iriEncode(text string) string {
	const keep = "/#%[]=:;$&()+,!?@'~*-._"
	var out strings.Builder
	for _, c := range []byte(text) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(keep, c) >= 0 {
			out.WriteByte(c)
			continue
		}
		fmt.Fprintf(&out, "%%%02X", c)
	}
	return out.String()
}

// unorderedList renders nested lists as <li> items; a list following an item
// becomes its sublist.
func unorderedList(items []any, depth int) string {
	indent := strings.Repeat("\t", depth)
	var lines []string
	for i := 0; i < len(items); i++ {
		if isSequence(items[i]) {
			continue
		}
		var content string
		if safe, ok := items[i].(safeString); ok {
			content = string(safe)
		} else {
			content = escapeHTML(fmt.Sprint(items[i]))
		}
		if i+1 < len(items) && isSequence(items[i+1]) {
			content += "\n" + indent + "<ul>\n" + unorderedList(listValues(items[i+1]), depth+1) + "\n" + indent + "</ul>\n" + indent
		}
		lines = append(lines, indent+"<li>"+content+"</li>")
	}
	return strings.Join(lines, "\n")
}

func isSequence(value any) bool {
	kind := reflect.ValueOf(value).Kind()
	return kind == reflect.Slice || kind == reflect.Array
}

func hasSafe(items []any) bool {
	for _, item := range items {
		if _, ok := item.(safeString); ok {
			return true
		}
	}
	return false
}

// escapeUnlessSafe escapes text unless the filtered value is marked safe.
func escapeUnlessSafe(value any, text string) string {
	if _, safe := value.(safeString); safe {
		return text
	}
	return escapeHTML(text)
}
