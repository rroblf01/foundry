package templates

import (
	"encoding/json"
	"fmt"
	"math"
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
		translated := text()
		if state.engine.Translate != nil {
			translated = state.engine.Translate(translated)
		}
		return translated, nil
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
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		pattern := ""
		if len(args) > 0 {
			pattern = fmt.Sprint(args[0])
		}
		return formats.DateFormat(stamp, pattern, formats.DefaultLocale()), nil
	case "time":
		stamp, ok := asTime(value)
		if !ok {
			return "", nil
		}
		pattern := ""
		if len(args) > 0 {
			pattern = fmt.Sprint(args[0])
		}
		return formats.TimeFormat(stamp, pattern, formats.DefaultLocale()), nil
	case "localtime":
		stamp, ok := asTime(value)
		if !ok {
			return value, nil
		}
		return timezone.TemplateLocaltime(stamp), nil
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
		escaped := escapeHTML(text())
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
	case "slice":
		start, end := 0, -1
		if len(args) > 0 {
			parts := strings.SplitN(fmt.Sprint(args[0]), ":", 2)
			if len(parts) == 2 {
				if parts[0] != "" {
					start, _ = strconv.Atoi(parts[0])
				}
				if parts[1] != "" {
					end, _ = strconv.Atoi(parts[1])
				}
			} else {
				end, _ = strconv.Atoi(parts[0])
			}
		}
		return sliceValue(value, start, end), nil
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

func sliceValue(value any, start, end int) any {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		if text, ok := value.(string); ok {
			runes := []rune(text)
			if start < 0 {
				start = 0
			}
			if end < 0 || end > len(runes) {
				end = len(runes)
			}
			if start > end {
				return ""
			}
			return string(runes[start:end])
		}
		return value
	}
	length := rv.Len()
	if start < 0 {
		start = 0
	}
	if end < 0 || end > length {
		end = length
	}
	if start > length {
		start = length
	}
	if start > end {
		start = end
	}
	out := make([]any, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, rv.Index(i).Interface())
	}
	return out
}

func slugify(text string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			builder.WriteRune(r)
			lastDash = false
		case unicode.IsSpace(r) || r == '-' || r == '_' || unicode.IsPunct(r):
			if !lastDash && builder.Len() > 0 {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(builder.String(), "-")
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

var urlizePattern = regexp.MustCompile(`(https?://[^\s<]+)`)

func urlize(text string, limit int) string {
	escaped := escapeHTML(text)
	return urlizePattern.ReplaceAllStringFunc(escaped, func(match string) string {
		label := match
		if limit > 0 && len(label) > limit {
			label = label[:limit] + "…"
		}
		return `<a href="` + match + `">` + escapeHTML(label) + `</a>`
	})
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
