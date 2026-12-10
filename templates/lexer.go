package templates

import (
	"fmt"
	"strings"
)

type tokenKind int

const (
	tokenText tokenKind = iota
	tokenVar
	tokenTag
)

type token struct {
	kind    tokenKind
	content string
	line    int
}

func lex(source string) ([]token, error) {
	var tokens []token
	line := 1
	for i := 0; i < len(source); {
		start := strings.IndexByte(source[i:], '{')
		if start < 0 {
			if i < len(source) {
				tokens = append(tokens, token{kind: tokenText, content: source[i:], line: line})
			}
			break
		}
		start += i
		if start > i {
			text := source[i:start]
			tokens = append(tokens, token{kind: tokenText, content: text, line: line})
			line += strings.Count(text, "\n")
			i = start
		}
		if start+1 >= len(source) {
			tokens = append(tokens, token{kind: tokenText, content: source[start:], line: line})
			break
		}
		switch source[start+1] {
		case '{':
			end := strings.Index(source[start+2:], "}}")
			if end < 0 {
				return nil, fmt.Errorf("templates: unterminated variable at line %d", line)
			}
			content := source[start+2 : start+2+end]
			tokens = append(tokens, token{kind: tokenVar, content: content, line: line})
			consumed := source[start : start+2+end+2]
			line += strings.Count(consumed, "\n")
			i = start + 2 + end + 2
		case '%':
			end := strings.Index(source[start+2:], "%}")
			if end < 0 {
				return nil, fmt.Errorf("templates: unterminated tag at line %d", line)
			}
			content := strings.TrimSpace(source[start+2 : start+2+end])
			consumed := source[start : start+2+end+2]
			line += strings.Count(consumed, "\n")
			i = start + 2 + end + 2

			name := firstField(content)
			switch name {
			case "raw", "verbatim":
				closing := "{% end" + name + " %}"
				closeIndex := strings.Index(source[i:], closing)
				if closeIndex < 0 {
					return nil, fmt.Errorf("templates: missing end%s at line %d", name, line)
				}
				raw := source[i : i+closeIndex]
				if raw != "" {
					tokens = append(tokens, token{kind: tokenText, content: raw, line: line})
				}
				line += strings.Count(source[i:i+closeIndex+len(closing)], "\n")
				i += closeIndex + len(closing)
			case "comment":
				closing := "{% endcomment %}"
				closeIndex := strings.Index(source[i:], closing)
				if closeIndex < 0 {
					return nil, fmt.Errorf("templates: missing endcomment at line %d", line)
				}
				line += strings.Count(source[i:i+closeIndex+len(closing)], "\n")
				i += closeIndex + len(closing)
			default:
				tokens = append(tokens, token{kind: tokenTag, content: content, line: line})
			}
		case '#':
			end := strings.Index(source[start+2:], "#}")
			if end < 0 {
				return nil, fmt.Errorf("templates: unterminated comment at line %d", line)
			}
			consumed := source[start : start+2+end+2]
			line += strings.Count(consumed, "\n")
			i = start + 2 + end + 2
		default:
			tokens = append(tokens, token{kind: tokenText, content: source[start : start+1], line: line})
			i = start + 1
		}
	}
	return tokens, nil
}

func firstField(content string) string {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
