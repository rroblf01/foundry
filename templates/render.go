package templates

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/formats"
)

var spacelessPattern = regexp.MustCompile(`>\s+<`)

func renderNode(item node, state *renderState, ctx *context, w io.Writer) error {
	switch typed := item.(type) {
	case textNode:
		_, err := io.WriteString(w, typed.text)
		return err

	case varNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		for _, call := range typed.filters {
			value, err = applyFilter(value, call, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
		}
		return state.writeOutput(w, value)

	case ifNode:
		for _, branch := range typed.branches {
			ok, err := evalCondition(branch.cond, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			if ok {
				return renderNodes(branch.body, state, ctx, w)
			}
		}
		return renderNodes(typed.elseBody, state, ctx, w)

	case forNode:
		sequence, err := eval(typed.seq, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		sequence = iterable(sequence)
		length := sequenceLen(sequence)
		if length == 0 {
			return renderNodes(typed.empty, state, ctx, w)
		}
		var parentLoop any
		if value, ok := ctx.get("forloop"); ok {
			parentLoop = value
		}
		sequenceValue := reflect.ValueOf(sequence)
		for sequenceValue.Kind() == reflect.Pointer || sequenceValue.Kind() == reflect.Interface {
			if sequenceValue.IsNil() {
				break
			}
			sequenceValue = sequenceValue.Elem()
		}
		frame := acquireLoopFrame(len(typed.names), typed.usesForloop)
		defer releaseLoopFrame(frame)
		loopData := frame.data
		var loopVars map[string]any
		if typed.usesForloop {
			loopVars = frame.forloop
			loopData["forloop"] = loopVars
		}
		loopCtx := ctx.child(loopData)
		for index := 0; index < length; index++ {
			var element any
			position := index
			if typed.reversed {
				position = length - 1 - index
			}
			if position < sequenceValue.Len() {
				element = sequenceValue.Index(position).Interface()
			} else {
				element = sequenceAt(sequence, position)
			}
			if typed.needsClear {
				clear(loopData)
			}
			assignLoopVariables(loopData, typed.names, element)
			if typed.usesForloop {
				loopVars["counter"] = index + 1
				loopVars["counter0"] = index
				loopVars["revcounter"] = length - index
				loopVars["revcounter0"] = length - index - 1
				loopVars["first"] = index == 0
				loopVars["last"] = index == length-1
				loopVars["parentloop"] = parentLoop
				loopData["forloop"] = loopVars
			}
			if err := renderNodes(typed.body, state, loopCtx, w); err != nil {
				return err
			}
		}
		return nil

	case *blockNode:
		chain := appendBlockUnique(append([]*blockNode(nil), state.overrides[typed.name]...), typed)
		return renderBlockChain(state, ctx, w, chain, 0)

	case includeNode:
		name, err := eval(typed.name, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		templateName, ok := name.(string)
		if !ok {
			return fmt.Errorf("line %d: include needs a template name", typed.line)
		}
		template, err := state.engine.Load(templateName)
		if err != nil {
			return err
		}
		data := make(map[string]any, len(typed.with))
		for _, pair := range typed.with {
			value, err := eval(pair.value, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			data[pair.key] = value
		}
		child := &context{data: data}
		if !typed.only {
			child.parent = ctx
		}
		return template.render(state, child, w)

	case withNode:
		data := make(map[string]any, len(typed.pairs))
		for _, pair := range typed.pairs {
			value, err := eval(pair.value, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			data[pair.key] = value
		}
		return renderNodes(typed.body, state, ctx.child(data), w)

	case spacelessNode:
		var buffer strings.Builder
		if err := renderNodes(typed.body, state, ctx, &buffer); err != nil {
			return err
		}
		output := spacelessPattern.ReplaceAllString(buffer.String(), "><")
		_, err := io.WriteString(w, strings.TrimSpace(output))
		return err

	case autoescapeNode:
		previous := state.autoescape
		state.autoescape = typed.on
		err := renderNodes(typed.body, state, ctx, w)
		state.autoescape = previous
		return err

	case blockTranslateNode:
		return renderBlockTranslate(typed, state, ctx, w)

	case asNode:
		var buffer bytes.Buffer
		if err := renderNodes(typed.body, state, ctx, &buffer); err != nil {
			return err
		}
		ctx.set(typed.name, safeString(buffer.String()))
		return nil

	case urlNode:
		nameValue, err := eval(typed.name, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		name, ok := nameValue.(string)
		if !ok {
			return fmt.Errorf("line %d: url needs a name", typed.line)
		}
		if state.engine.URLResolver == nil {
			return fmt.Errorf("line %d: no URL resolver configured", typed.line)
		}
		args := make([]any, len(typed.args))
		for i, arg := range typed.args {
			value, err := eval(arg, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			args[i] = value
		}
		if len(typed.kwargs) > 0 {
			kwargs := make(map[string]any, len(typed.kwargs))
			for _, pair := range typed.kwargs {
				value, err := eval(pair.value, state, ctx)
				if err != nil {
					return fmt.Errorf("line %d: %w", typed.line, err)
				}
				kwargs[pair.key] = value
			}
			args = []any{kwargs}
		}
		var url string
		if state.engine.LocalizedURLResolver != nil {
			url, err = state.engine.LocalizedURLResolver(state.locale(), name, args...)
		} else {
			url, err = state.engine.URLResolver(name, args...)
		}
		if err != nil {
			if typed.silent {
				return nil
			}
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		return writeValue(w, url, state.autoescape)

	case mediaPrefixNode:
		prefix := state.engine.MediaURL
		if settings, ok := conf.Lookup(); ok && prefix == "" {
			prefix = settings.MediaURL
		}
		if prefix == "" {
			prefix = "/media/"
		}
		_, err := io.WriteString(w, escapeHTML(strings.TrimSuffix(prefix, "/")+"/"))
		return err

	case partialNode:
		body, ok := state.partials[typed.name]
		if !ok {
			return fmt.Errorf("line %d: unknown partial %q", typed.line, typed.name)
		}
		if state.partialDepth >= maxPartialDepth {
			return fmt.Errorf("line %d: partial %q recurses", typed.line, typed.name)
		}
		state.partialDepth++
		defer func() { state.partialDepth-- }()
		return renderNodes(body, state, ctx, w)

	case staticNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		name := strings.TrimPrefix(fmt.Sprint(value), "/")
		if hashed, ok := state.engine.StaticManifest[name]; ok {
			name = hashed
		}
		prefix := state.engine.StaticURL
		if prefix == "" {
			prefix = "/static/"
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		_, err = io.WriteString(w, escapeHTML(prefix+name))
		return err

	case cacheNode:
		return state.engine.renderCacheNode(typed, state, ctx, w)

	case customTagNode:
		args := make([]any, len(typed.args))
		for i, arg := range typed.args {
			value, err := eval(arg, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			args[i] = value
		}
		if len(typed.kwargs) > 0 {
			kwargs := make(Kwargs, len(typed.kwargs))
			for _, pair := range typed.kwargs {
				value, err := eval(pair.value, state, ctx)
				if err != nil {
					return fmt.Errorf("line %d: %w", typed.line, err)
				}
				kwargs[pair.key] = value
			}
			args = append(args, kwargs)
		}
		output, err := typed.fn(args, ctx.flatten())
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		if typed.assign != "" {
			ctx.set(typed.assign, output)
			return nil
		}
		return writeValue(w, output, state.autoescape)

	case nowNode:
		pattern := typed.pattern
		if pattern == "" {
			pattern = "N j, Y"
		}
		now := formats.FormatValue(state.localTime(time.Now()), pattern, state.locale())
		_, err := io.WriteString(w, escapeHTML(now))
		return err

	case firstOfNode:
		for _, candidate := range typed.values {
			value, err := eval(candidate, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			if truthy(value) {
				return state.writeOutput(w, value)
			}
		}
		return nil

	case *cycleNode:
		values := make([]any, len(typed.values))
		for i, candidate := range typed.values {
			value, err := eval(candidate, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			values[i] = value
		}
		if state.cycles == nil {
			state.cycles = make(map[*cycleNode]int)
		}
		index := state.cycles[typed] % len(values)
		state.cycles[typed] = index + 1
		value := values[index]
		if typed.name != "" {
			ctx.set(typed.name, value)
		}
		if typed.silent {
			return nil
		}
		return state.writeOutput(w, value)

	case resetCycleNode:
		delete(state.cycles, typed.cycle)
		return nil

	case queryStringNode:
		return renderQueryString(typed, state, ctx, w)

	case widthRatioNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		maximum, err := eval(typed.max, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		width, err := eval(typed.width, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		v, _ := number(value)
		m, _ := number(maximum)
		widthValue, _ := number(width)
		if m == 0 {
			_, err := io.WriteString(w, "0")
			return err
		}
		result := int64(math.Round(v * widthValue / m))
		_, err = io.WriteString(w, fmt.Sprint(result))
		return err

	case templateTagNode:
		_, err := io.WriteString(w, typed.kind)
		return err

	case *ifChangedNode:
		var output string
		if len(typed.values) == 0 {
			var buffer bytes.Buffer
			if err := renderNodes(typed.body, state, ctx, &buffer); err != nil {
				return err
			}
			output = buffer.String()
		} else {
			parts := make([]string, len(typed.values))
			for i, candidate := range typed.values {
				value, err := eval(candidate, state, ctx)
				if err != nil {
					return fmt.Errorf("line %d: %w", typed.line, err)
				}
				parts[i] = fmt.Sprint(value)
			}
			output = strings.Join(parts, "\x00")
		}
		if state.ifchanged == nil {
			state.ifchanged = make(map[*ifChangedNode]string)
		}
		if previous, ok := state.ifchanged[typed]; ok && previous == output {
			return renderNodes(typed.elseBody, state, ctx, w)
		}
		state.ifchanged[typed] = output
		if len(typed.values) == 0 {
			_, err := io.WriteString(w, output)
			return err
		}
		return renderNodes(typed.body, state, ctx, w)

	case filterBlockNode:
		var buffer bytes.Buffer
		if err := renderNodes(typed.body, state, ctx, &buffer); err != nil {
			return err
		}
		var value any = buffer.String()
		for _, call := range typed.filters {
			next, err := applyFilter(value, call, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			value = next
		}
		return writeValue(w, value, state.autoescape)

	case loremNode:
		_, err := io.WriteString(w, loremText(typed.count, typed.mode))
		return err

	case regroupNode:
		sequence, err := eval(typed.sequence, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		groups := regroupSequence(sequence, typed.attribute)
		ctx.set(typed.name, groups)
		return nil

	case debugNode:
		return writeDebug(w, state, ctx)

	case languagesNode:
		settings, ok := conf.Lookup()
		if !ok {
			settings = &conf.Settings{}
		}
		ctx.set(typed.name, settings.AvailableLanguages())
		return nil

	case transNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		text := ""
		if value != nil {
			text = fmt.Sprint(value)
		}
		msgContext := ""
		if typed.context != nil {
			value, err := eval(typed.context, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			msgContext = fmt.Sprint(value)
		}
		if !typed.noop {
			text = state.gettext(msgContext, text)
		}
		return writeValue(w, text, state.autoescape)

	case localizeNode:
		previous := state.localize
		state.localize = localizeOff
		if typed.on {
			state.localize = localizeOn
		}
		defer func() { state.localize = previous }()
		return renderNodes(typed.body, state, ctx, w)

	case localtimeNode:
		previous := state.noLocaltime
		state.noLocaltime = !typed.on
		defer func() { state.noLocaltime = previous }()
		return renderNodes(typed.body, state, ctx, w)

	case timezoneNode:
		value, err := eval(typed.zone, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		location, err := parseLocation(value)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		previous := state.zone
		state.zone = location
		defer func() { state.zone = previous }()
		return renderNodes(typed.body, state, ctx, w)

	case languageNode:
		value, err := eval(typed.language, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		previous := state.language
		state.language = ""
		if value != nil {
			state.language = fmt.Sprint(value)
		}
		defer func() { state.language = previous }()
		return renderNodes(typed.body, state, ctx, w)

	case currentNode:
		if typed.timezone {
			ctx.set(typed.name, state.location().String())
		} else {
			ctx.set(typed.name, state.locale())
		}
		return nil

	case csrfNode:
		token := ""
		if value, ok := ctx.get("csrf_token"); ok {
			if lazy, ok := value.(interface{ TokenString() string }); ok {
				token = lazy.TokenString()
			} else {
				token = fmt.Sprint(value)
			}
		}
		if token == "" && state.engine.CSRFToken != nil {
			token = state.engine.CSRFToken()
		}
		if token == "" {
			return nil
		}
		_, err := io.WriteString(w, `<input type="hidden" name="csrfmiddlewaretoken" value="`+
			escapeHTML(token)+`">`)
		return err

	case nil:
		return nil
	}
	return fmt.Errorf("templates: unknown node %T", item)
}

func renderNodes(nodes []node, state *renderState, ctx *context, w io.Writer) error {
	for _, item := range nodes {
		if err := renderNode(item, state, ctx, w); err != nil {
			return err
		}
	}
	return nil
}

func renderBlockChain(state *renderState, ctx *context, w io.Writer, chain []*blockNode, index int) error {
	if index >= len(chain) {
		return nil
	}
	state.frames = append(state.frames, blockFrame{chain: chain, index: index})
	defer func() { state.frames = state.frames[:len(state.frames)-1] }()
	return renderNodes(chain[index].body, state, ctx, w)
}

func evalCondition(condition expr, state *renderState, ctx *context) (bool, error) {
	value, err := eval(condition, state, ctx)
	if err != nil {
		return false, err
	}
	return truthy(value), nil
}

// displayTime renders a time the way Django does, with the locale's
// DATETIME_FORMAT. The zero time renders as nothing.
func displayTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return formats.DateTimeFormat(value, "", formats.DefaultLocale())
}

type mediaPrefixNode struct{}

// maxPartialDepth stops partials that include themselves.
const maxPartialDepth = 100

func writeValue(w io.Writer, value any, autoescape bool) error {
	if value == nil {
		return nil
	}
	// A zero time is Go's missing date; Django renders None dates as nothing.
	if stamp, ok := value.(time.Time); ok && stamp.IsZero() {
		return nil
	}
	text := ""
	switch typed := value.(type) {
	case safeString:
		_, err := io.WriteString(w, string(typed))
		return err
	case HTMLer:
		if rv := reflect.ValueOf(typed); rv.Kind() == reflect.Pointer && rv.IsNil() {
			return nil
		}
		_, err := io.WriteString(w, typed.TemplateHTML())
		return err
	case string:
		text = typed
	case []byte:
		text = string(typed)
	case bool:
		if typed {
			text = "True"
		} else {
			text = "False"
		}
	case int:
		text = strconv.Itoa(typed)
	case int8:
		text = strconv.FormatInt(int64(typed), 10)
	case int16:
		text = strconv.FormatInt(int64(typed), 10)
	case int32:
		text = strconv.FormatInt(int64(typed), 10)
	case int64:
		text = strconv.FormatInt(typed, 10)
	case uint:
		text = strconv.FormatUint(uint64(typed), 10)
	case uint8:
		text = strconv.FormatUint(uint64(typed), 10)
	case uint16:
		text = strconv.FormatUint(uint64(typed), 10)
	case uint32:
		text = strconv.FormatUint(uint64(typed), 10)
	case uint64:
		text = strconv.FormatUint(typed, 10)
	case float32:
		text = strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case float64:
		text = strconv.FormatFloat(typed, 'g', -1, 64)
	case time.Time:
		text = displayTime(typed)
	case *time.Time:
		if typed != nil {
			text = displayTime(*typed)
		}
	default:
		text = fmt.Sprint(value)
	}
	if autoescape {
		text = escapeHTML(text)
	}
	_, err := io.WriteString(w, text)
	return err
}

var htmlEscaper = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&#34;",
	"'", "&#39;",
)

func escapeHTML(text string) string {
	return htmlEscaper.Replace(text)
}

type loopFrame struct {
	data    map[string]any
	forloop map[string]any
}

var loopFramePool = sync.Pool{New: func() any { return &loopFrame{} }}

func acquireLoopFrame(nameCount int, usesForloop bool) *loopFrame {
	frame := loopFramePool.Get().(*loopFrame)
	if frame.data == nil {
		frame.data = make(map[string]any, nameCount+1)
	} else {
		clear(frame.data)
	}
	if usesForloop {
		if frame.forloop == nil {
			frame.forloop = make(map[string]any, 7)
		} else {
			clear(frame.forloop)
		}
		frame.data["forloop"] = frame.forloop
	}
	return frame
}

func releaseLoopFrame(frame *loopFrame) {
	if frame == nil {
		return
	}
	clear(frame.data)
	if frame.forloop != nil {
		clear(frame.forloop)
	}
	loopFramePool.Put(frame)
}

// iterable turns maps and strings into slices the loop can index: a map yields
// its sorted keys, as iterating a dict does, and a string yields characters.
// sequencer is implemented by values, such as a page of results, that
// templates loop over directly.
type sequencer interface{ TemplateItems() []any }

func iterable(value any) any {
	if items, ok := value.(sequencer); ok {
		return items.TemplateItems()
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		keys := sortedMapKeys(rv)
		out := make([]any, len(keys))
		for i, key := range keys {
			out[i] = key.Interface()
		}
		return out
	case reflect.String:
		var out []string
		for _, char := range rv.String() {
			out = append(out, string(char))
		}
		return out
	}
	return value
}

func sortedMapKeys(rv reflect.Value) []reflect.Value {
	keys := rv.MapKeys()
	slices.SortFunc(keys, func(a, b reflect.Value) int {
		switch {
		case a.CanInt():
			return cmp.Compare(a.Int(), b.Int())
		case a.CanUint():
			return cmp.Compare(a.Uint(), b.Uint())
		}
		return strings.Compare(fmt.Sprint(a.Interface()), fmt.Sprint(b.Interface()))
	})
	return keys
}

// mapView implements the dict methods items, keys and values.
func mapView(rv reflect.Value, name string) any {
	if name != "items" && name != "keys" && name != "values" {
		return nil
	}
	keys := sortedMapKeys(rv)
	out := make([]any, len(keys))
	for i, key := range keys {
		switch name {
		case "items":
			out[i] = []any{key.Interface(), rv.MapIndex(key).Interface()}
		case "keys":
			out[i] = key.Interface()
		default:
			out[i] = rv.MapIndex(key).Interface()
		}
	}
	return out
}

func sequenceLen(value any) int {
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
	case reflect.Slice, reflect.Array:
		return rv.Len()
	}
	return 0
}

func sequenceAt(value any, index int) any {
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		rv = rv.Elem()
	}
	if index >= 0 && index < rv.Len() {
		return rv.Index(index).Interface()
	}
	return nil
}

func assignLoopVariables(data map[string]any, names []string, element any) {
	if len(names) == 1 {
		data[names[0]] = element
		return
	}
	rv := reflect.ValueOf(element)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		for i, name := range names {
			if i < rv.Len() {
				data[name] = rv.Index(i).Interface()
			}
		}
		return
	}
	data[names[0]] = element
}

func regroupSequence(sequence any, attribute string) []any {
	value := reflect.ValueOf(sequence)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if !value.IsValid() || (value.Kind() != reflect.Slice && value.Kind() != reflect.Array) {
		return nil
	}
	type group struct {
		Grouper any
		List    []any
	}
	var groups []group
	index := map[string]int{}
	for i := 0; i < value.Len(); i++ {
		item := value.Index(i).Interface()
		grouper := attributeValue(item, attribute)
		key := fmt.Sprint(grouper)
		position, ok := index[key]
		if !ok {
			position = len(groups)
			index[key] = position
			groups = append(groups, group{Grouper: grouper})
		}
		groups[position].List = append(groups[position].List, item)
	}
	out := make([]any, len(groups))
	for i := range groups {
		out[i] = groups[i]
	}
	return out
}

func attributeValue(item any, attribute string) any {
	value := reflect.ValueOf(item)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return nil
	}
	switch value.Kind() {
	case reflect.Struct:
		field := value.FieldByName(attribute)
		if !field.IsValid() {
			field = value.FieldByNameFunc(func(name string) bool { return strings.EqualFold(name, attribute) })
		}
		if field.IsValid() && field.CanInterface() {
			return civilValue(accessPlanFor(value.Type(), attribute), field.Interface())
		}
	case reflect.Map:
		key := reflect.ValueOf(attribute)
		if key.Type().AssignableTo(value.Type().Key()) {
			result := value.MapIndex(key)
			if result.IsValid() && result.CanInterface() {
				return result.Interface()
			}
		}
	}
	return nil
}

var loremWords = []string{
	"lorem", "ipsum", "dolor", "sit", "amet", "consectetur", "adipisicing", "elit",
	"sed", "do", "eiusmod", "tempor", "incididunt", "ut", "labore", "et", "dolore",
	"magna", "aliqua", "enim", "ad", "minim", "veniam", "quis", "nostrud",
}

func loremText(count int, mode string) string {
	if count < 1 {
		count = 1
	}
	words := make([]string, 0, count*len(loremWords))
	for len(words) < count*50 {
		words = append(words, loremWords...)
	}
	switch mode {
	case "p":
		paragraphs := make([]string, count)
		for i := range paragraphs {
			sentence := strings.Join(words[i*20:(i+1)*20], " ")
			paragraphs[i] = "<p>" + sentence + ".</p>"
		}
		return strings.Join(paragraphs, "\n")
	case "b":
		blocks := make([]string, count)
		for i := range blocks {
			blocks[i] = strings.Join(words[i*30:(i+1)*30], " ")
		}
		return strings.Join(blocks, "\n\n")
	default:
		return strings.Join(words[:count], " ")
	}
}
