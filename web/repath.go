package web

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
)

// RePath creates a route from a regular expression, like Django's re_path.
// The expression is written without the leading slash ("^articles/(?P<year>[0-9]{4})/$")
// and matches a prefix unless it ends with "$". Named groups become Params;
// with no named group they are "1", "2" and so on.
func RePath(expression string, handler Handler, name ...string) *Route {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(expression, "^"), "/")
	route := Path("/"+trimmed, handler, name...)
	route.expression, route.prefix = "^"+trimmed, "/"
	return route
}

func compileRegex(prefix, expression string) ([]pathSegment, *regexp.Regexp, error) {
	segments, start, err := compilePattern(prefix)
	if err != nil {
		return nil, nil, err
	}
	source := strings.TrimSuffix(start.String(), "$") + "(?:" + strings.TrimPrefix(expression, "^") + ")"
	// A final "$" must stay an anchor of the whole expression.
	compiled, err := regexp.Compile(source)
	if err != nil {
		return nil, nil, fmt.Errorf("web: compile %q: %w", expression, err)
	}
	return segments, compiled, nil
}

func regexParams(expression *regexp.Regexp, matches []string) map[string]string {
	params := make(map[string]string, len(matches))
	names := expression.SubexpNames()
	named := false
	for i, name := range names {
		if name != "" {
			named = true
			params[name] = matches[i]
		}
	}
	if !named {
		for i := 1; i < len(matches); i++ {
			params[strconv.Itoa(i)] = matches[i]
		}
	}
	return params
}

var errMissingArgument = errors.New("needs more arguments")

type regexReverser struct {
	positional []any
	named      Kwargs
	used       int
}

// reverseRegex rebuilds a path from the route's expression, filling its
// capturing groups with args.
func (route *Route) reverseRegex(args []any) (string, error) {
	reverser := &regexReverser{positional: args}
	if len(args) == 1 {
		if kwargs, ok := args[0].(Kwargs); ok {
			reverser.positional, reverser.named = nil, kwargs
		}
	}
	var out strings.Builder
	for _, segment := range route.segments {
		if segment.name == "" {
			out.WriteString(segment.literal)
			continue
		}
		value, err := reverser.next(segment.name)
		if err != nil {
			return "", err
		}
		text, err := formatConverter(segment.kind, value)
		if err != nil {
			return "", err
		}
		out.WriteString(text)
	}
	parsed, err := syntax.Parse(strings.TrimPrefix(route.expression, "^"), syntax.Perl)
	if err != nil {
		return "", err
	}
	if err := reverser.walk(&out, parsed); err != nil {
		return "", err
	}
	if total := len(reverser.positional) + len(reverser.named); reverser.used != total {
		return "", fmt.Errorf("got %d arguments, uses %d", total, reverser.used)
	}
	return out.String(), nil
}

func (r *regexReverser) next(name string) (any, error) {
	if r.named != nil {
		value, ok := r.named[name]
		if !ok {
			return nil, fmt.Errorf("needs argument %q: %w", name, errMissingArgument)
		}
		r.used++
		return value, nil
	}
	if r.used >= len(r.positional) {
		return nil, errMissingArgument
	}
	r.used++
	return r.positional[r.used-1], nil
}

func (r *regexReverser) walk(out *strings.Builder, node *syntax.Regexp) error {
	switch node.Op {
	case syntax.OpLiteral:
		for _, char := range node.Rune {
			out.WriteString(url.PathEscape(string(char)))
			if char == '/' {
				text := strings.TrimSuffix(out.String(), "%2F") + "/"
				out.Reset()
				out.WriteString(text)
			}
		}
	case syntax.OpCapture:
		value, err := r.next(node.Name)
		if err != nil {
			return err
		}
		text := valueString(value)
		matched, err := regexp.MatchString("^(?:"+node.Sub[0].String()+")$", text)
		if err != nil || !matched {
			return fmt.Errorf("%q does not match %s", text, node.Sub[0])
		}
		parts := strings.Split(text, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		out.WriteString(strings.Join(parts, "/"))
	case syntax.OpConcat:
		for _, sub := range node.Sub {
			if err := r.walk(out, sub); err != nil {
				return err
			}
		}
	case syntax.OpQuest, syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		optional := node.Op == syntax.OpQuest || node.Op == syntax.OpStar || (node.Op == syntax.OpRepeat && node.Min == 0)
		if !optional {
			return r.walk(out, node.Sub[0])
		}
		if node.Sub[0].MaxCap() == 0 {
			return nil
		}
		// An optional part is written only when its arguments were given.
		used, length := r.used, out.Len()
		if err := r.walk(out, node.Sub[0]); errors.Is(err, errMissingArgument) {
			text := out.String()[:length]
			out.Reset()
			out.WriteString(text)
			r.used = used
		} else if err != nil {
			return err
		}
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText:
	default:
		return fmt.Errorf("cannot reverse %s", node)
	}
	return nil
}
