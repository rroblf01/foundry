package templates

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
)

type blockTranslateNode struct {
	singular, plural string
	// values binds the placeholders declared with "with" and "count" or used
	// directly in the block.
	values  []keyValue
	count   string
	trimmed bool
	asName  string
	context expr
	line    int
}

var translatePlaceholder = regexp.MustCompile(`%\(([\w.]+)\)s|%%`)

// TrimMessage joins the non-blank lines of a message with single spaces, as
// {% blocktranslate trimmed %} does.
func TrimMessage(text string) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, " ")
}

// parseBlockTranslate reads {% blocktranslate [with a=x] [count n=y] [trimmed]
// [asvar name] %} ... [{% plural %} ...] {% endblocktranslate %}.
func (p *templateParser) parseBlockTranslate(tag, rest string, line int) ([]node, error) {
	words, err := splitWords(rest)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	block := blockTranslateNode{line: line}
	counting := false
	for i := 0; i < len(words); i++ {
		switch words[i] {
		case "with":
			counting = false
		case "count":
			counting = true
		case "trimmed":
			block.trimmed = true
		case "context":
			if i+1 >= len(words) {
				return nil, fmt.Errorf("line %d: context needs a value", line)
			}
			i++
			parsed, err := parseFilteredValue(words[i])
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			block.context = parsed
		case "asvar":
			if i+1 >= len(words) {
				return nil, fmt.Errorf("line %d: asvar needs a name", line)
			}
			i++
			block.asName = words[i]
		default:
			key, value, ok := strings.Cut(words[i], "=")
			if !ok {
				return nil, fmt.Errorf("line %d: blocktranslate expects name=value, got %q", line, words[i])
			}
			parsed, err := parseFilteredValue(value)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			block.values = append(block.values, keyValue{key: key, value: parsed})
			if counting {
				block.count = key
				counting = false
			}
		}
	}
	declared := make(map[string]bool, len(block.values))
	for _, pair := range block.values {
		declared[pair.key] = true
	}
	message := func(nodes []node) (string, error) {
		var out strings.Builder
		for _, item := range nodes {
			switch typed := item.(type) {
			case textNode:
				out.WriteString(strings.ReplaceAll(typed.text, "%", "%%"))
			case varNode:
				variable, ok := sourceExpr(typed.value).(varExpr)
				if !ok || len(typed.filters) > 0 {
					return "", fmt.Errorf("line %d: blocktranslate only allows plain variables; use \"with\"", line)
				}
				name := strings.Join(variable.path, ".")
				if !declared[name] {
					declared[name] = true
					block.values = append(block.values, keyValue{key: name, value: compileExpr(variable)})
				}
				out.WriteString("%(" + name + ")s")
			default:
				return "", fmt.Errorf("line %d: tags are not allowed inside blocktranslate", line)
			}
		}
		if block.trimmed {
			return TrimMessage(out.String()), nil
		}
		return out.String(), nil
	}
	end := "end" + tag
	nodes, stop, err := p.parseNodes(map[string]bool{"plural": true, end: true})
	if err != nil {
		return nil, err
	}
	if block.singular, err = message(nodes); err != nil {
		return nil, err
	}
	if stop == "plural" {
		if block.count == "" {
			return nil, fmt.Errorf("line %d: plural needs a count", line)
		}
		if nodes, stop, err = p.parseNodes(map[string]bool{end: true}); err != nil {
			return nil, err
		}
		if block.plural, err = message(nodes); err != nil {
			return nil, err
		}
	}
	if stop != end {
		return nil, fmt.Errorf("line %d: missing %s", line, end)
	}
	return []node{block}, nil
}

func renderBlockTranslate(block blockTranslateNode, state *renderState, ctx *context, w io.Writer) error {
	rendered := make(map[string]string, len(block.values))
	count := 1
	for _, pair := range block.values {
		value, err := eval(pair.value, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", block.line, err)
		}
		if pair.key == block.count {
			if number, ok := number(value); ok {
				count = int(number)
			}
		}
		var buffer bytes.Buffer
		if err := state.writeOutput(&buffer, value); err != nil {
			return err
		}
		rendered[pair.key] = buffer.String()
	}
	msgContext := ""
	if block.context != nil {
		value, err := eval(block.context, state, ctx)
		if err != nil {
			return fmt.Errorf("line %d: %w", block.line, err)
		}
		msgContext = fmt.Sprint(value)
	}
	var message string
	if block.plural != "" {
		message = state.ngettext(msgContext, block.singular, block.plural, count)
	} else {
		message = state.gettext(msgContext, block.singular)
	}
	out := translatePlaceholder.ReplaceAllStringFunc(message, func(match string) string {
		if match == "%%" {
			return "%"
		}
		if value, ok := rendered[match[2:len(match)-2]]; ok {
			return value
		}
		return match
	})
	if block.asName != "" {
		ctx.set(block.asName, safeString(out))
		return nil
	}
	_, err := io.WriteString(w, out)
	return err
}
