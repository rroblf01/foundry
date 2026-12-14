package templates

import (
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"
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
		return writeValue(w, value, state.autoescape)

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
		length := sequenceLen(sequence)
		if length == 0 {
			return renderNodes(typed.empty, state, ctx, w)
		}
		var parentLoop any
		if value, ok := ctx.get("forloop"); ok {
			parentLoop = value
		}
		for index := 0; index < length; index++ {
			element := sequenceAt(sequence, index)
			data := make(map[string]any, len(typed.names)+1)
			assignLoopVariables(data, typed.names, element)
			data["forloop"] = map[string]any{
				"counter":     index + 1,
				"counter0":    index,
				"revcounter":  length - index,
				"revcounter0": length - index - 1,
				"first":       index == 0,
				"last":        index == length-1,
				"parentloop":  parentLoop,
			}
			if err := renderNodes(typed.body, state, ctx.child(data), w); err != nil {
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
		url, err := state.engine.URLResolver(name, args...)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		return writeValue(w, url, state.autoescape)

	case staticNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		name := strings.TrimPrefix(fmt.Sprint(value), "/")
		prefix := state.engine.StaticURL
		if prefix == "" {
			prefix = "/static/"
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		_, err = io.WriteString(w, escapeHTML(prefix+name))
		return err

	case customTagNode:
		args := make([]any, len(typed.args))
		for i, arg := range typed.args {
			value, err := eval(arg, state, ctx)
			if err != nil {
				return fmt.Errorf("line %d: %w", typed.line, err)
			}
			args[i] = value
		}
		output, err := typed.fn(args, ctx.flatten())
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		return writeValue(w, output, state.autoescape)

	case transNode:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", typed.line, err)
		}
		text := ""
		if value != nil {
			text = fmt.Sprint(value)
		}
		if state.engine.Translate != nil {
			text = state.engine.Translate(text)
		}
		return writeValue(w, text, state.autoescape)

	case csrfNode:
		token := ""
		if value, ok := ctx.get("csrf_token"); ok {
			token = fmt.Sprint(value)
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

func writeValue(w io.Writer, value any, autoescape bool) error {
	if value == nil {
		return nil
	}
	text := ""
	switch typed := value.(type) {
	case safeString:
		_, err := io.WriteString(w, string(typed))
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
