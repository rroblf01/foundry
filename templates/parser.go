package templates

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type node interface{}

type textNode struct{ text string }

type filterCall struct {
	name  string
	lower string
	args  []expr
}

type varNode struct {
	value   expr
	filters []filterCall
	line    int
}

type ifBranch struct {
	cond expr
	body []node
}

type ifNode struct {
	branches []ifBranch
	elseBody []node
	line     int
}

type forNode struct {
	names       []string
	seq         expr
	body        []node
	empty       []node
	line        int
	usesForloop bool
	needsClear  bool
	reversed    bool
}

type blockNode struct {
	name string
	body []node
	line int
}

type keyValue struct {
	key   string
	value expr
}

type includeNode struct {
	name expr
	with []keyValue
	only bool
	line int
}

type withNode struct {
	pairs []keyValue
	body  []node
	line  int
}

type spacelessNode struct {
	body []node
	line int
}

type autoescapeNode struct {
	on   bool
	body []node
	line int
}

// asNode stores the output of its body in a context variable.
type asNode struct {
	name string
	body []node
}

type urlNode struct {
	name   expr
	args   []expr
	line   int
	kwargs []keyValue
	silent bool
}

type csrfNode struct{ line int }

type staticNode struct {
	value expr
	line  int
}

type partialNode struct {
	name string
	line int
}

type customTagNode struct {
	fn     TagFunc
	args   []expr
	line   int
	kwargs []keyValue
	assign string
}

type nowNode struct {
	pattern string
	line    int
}

type firstOfNode struct {
	values []expr
	line   int
}

type cycleNode struct {
	values []expr
	name   string
	silent bool
	line   int
}

type widthRatioNode struct {
	value expr
	max   expr
	width expr
	line  int
}

type templateTagNode struct {
	kind string
	line int
}

type ifChangedNode struct {
	values   []expr
	body     []node
	elseBody []node
	line     int
}

type filterBlockNode struct {
	filters []filterCall
	body    []node
	line    int
}

type loremNode struct {
	count  int
	mode   string
	random bool
	line   int
}

type regroupNode struct {
	sequence  expr
	attribute string
	name      string
	line      int
}

type cacheNode struct {
	key     expr
	timeout expr
	tags    []expr
	body    []node
	line    int
}

type templateParser struct {
	// cycles records the {% cycle %} tags seen so far for resetcycle.
	lastCycle   *cycleNode
	namedCycles map[string]*cycleNode
	tokens      []token
	pos         int
	t           *Template
}

func parseSource(engine *Engine, name, source string) (*Template, error) {
	tokens, err := lex(source)
	if err != nil {
		return nil, err
	}
	template := &Template{
		engine:  engine,
		name:    name,
		blocks:  make(map[string]*blockNode),
		tags:    make(map[string]TagFunc),
		filters: make(map[string]FilterFunc),
	}
	parser := &templateParser{tokens: tokens, t: template}
	nodes, stop, err := parser.parseNodes(nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if stop != "" {
		return nil, fmt.Errorf("%s: unexpected %s", name, stop)
	}
	template.nodes = nodes
	return template, nil
}

func (p *templateParser) parseNodes(stop map[string]bool) ([]node, string, error) {
	var nodes []node
	for p.pos < len(p.tokens) {
		current := p.tokens[p.pos]
		switch current.kind {
		case tokenText:
			p.pos++
			nodes = append(nodes, textNode{text: current.content})
		case tokenVar:
			p.pos++
			value, filters, err := parseVariable(current.content)
			if err != nil {
				return nil, "", fmt.Errorf("line %d: %w", current.line, err)
			}
			nodes = append(nodes, varNode{value: value, filters: filters, line: current.line})
		case tokenTag:
			name := strings.ToLower(firstField(current.content))
			rest := strings.TrimSpace(current.content[len(firstField(current.content)):])
			if stop != nil && stop[name] {
				p.pos++
				if rest != "" {
					return nodes, name + " " + rest, nil
				}
				return nodes, name, nil
			}
			p.pos++
			parsed, err := p.parseTag(name, rest, current.line)
			if err != nil {
				return nil, "", err
			}
			if parsed != nil {
				nodes = append(nodes, parsed...)
			}
		}
	}
	return nodes, "", nil
}

func unquote(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
		return value[1 : len(value)-1]
	}
	return value
}

func (p *templateParser) parseCycle(rest string, line int) (*cycleNode, error) {
	words, err := splitWords(rest)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	// {% cycle name %} advances the cycle declared "as name".
	if len(words) == 1 {
		if named := p.namedCycles[words[0]]; named != nil {
			return named, nil
		}
	}
	cycle := cycleNode{line: line}
	for i := 0; i < len(words); i++ {
		switch {
		case words[i] == "as":
			if i+1 >= len(words) {
				return nil, fmt.Errorf("line %d: cycle as needs a name", line)
			}
			cycle.name = words[i+1]
			i++
		case words[i] == "silent":
			cycle.silent = true
		default:
			value, err := parseValue(words[i])
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			cycle.values = append(cycle.values, value)
		}
	}
	if len(cycle.values) == 0 {
		return nil, fmt.Errorf("line %d: cycle needs at least one value", line)
	}
	return &cycle, nil
}

func (p *templateParser) parseRegroup(rest string, line int) (node, error) {
	words, err := splitWords(rest)
	if err != nil || len(words) != 5 || words[1] != "by" || words[3] != "as" {
		return nil, fmt.Errorf("line %d: regroup syntax is list by attribute as name", line)
	}
	sequence, err := parseValue(words[0])
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	return regroupNode{sequence: sequence, attribute: words[2], name: words[4], line: line}, nil
}

// customTagNode parses the arguments of a custom tag. name=value arguments
// reach the function as a final Kwargs and "as name" stores the result.
func (p *templateParser) customTagNode(fn TagFunc, rest string, line int) ([]node, error) {
	words, err := splitWords(rest)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	result := customTagNode{fn: fn, line: line}
	if n := len(words); n >= 2 && words[n-2] == "as" && isIdentifier(words[n-1]) {
		result.assign, words = words[n-1], words[:n-2]
	}
	for _, word := range words {
		key, raw, keyword := strings.Cut(word, "=")
		keyword = keyword && isIdentifier(key)
		if !keyword {
			raw = word
		}
		value, err := parseFilteredValue(raw)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if keyword {
			result.kwargs = append(result.kwargs, keyValue{key: key, value: value})
			continue
		}
		result.args = append(result.args, value)
	}
	return []node{result}, nil
}

// parsePartialDef handles {% partialdef name [inline] %}: the body is rendered
// by {% partial name %}, and also in place when inline.
func (p *templateParser) parsePartialDef(rest string, line int) ([]node, error) {
	words, err := splitWords(rest)
	if err != nil || len(words) == 0 || len(words) > 2 || (len(words) == 2 && words[1] != "inline") {
		return nil, fmt.Errorf("line %d: partialdef syntax is partialdef name [inline]", line)
	}
	name := words[0]
	body, stop, err := p.parseNodes(map[string]bool{"endpartialdef": true})
	if err != nil {
		return nil, err
	}
	if stop != "endpartialdef" && stop != "endpartialdef "+name {
		return nil, fmt.Errorf("line %d: missing endpartialdef", line)
	}
	if _, exists := p.t.partials[name]; exists {
		return nil, fmt.Errorf("line %d: partial %q is already defined", line, name)
	}
	if p.t.partials == nil {
		p.t.partials = make(map[string][]node)
	}
	p.t.partials[name] = body
	if len(words) == 2 {
		return []node{partialNode{name: name, line: line}}, nil
	}
	return []node{}, nil
}

func (p *templateParser) parseLoad(rest string, line int) ([]node, error) {
	words, err := splitWords(rest)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("line %d: load needs a library name", line)
	}
	from := -1
	for i, word := range words {
		if strings.EqualFold(word, "from") {
			from = i
			break
		}
	}
	if from >= 0 {
		if from == 0 || from != len(words)-2 {
			return nil, fmt.Errorf("line %d: load syntax is load name ... from library", line)
		}
		libraryName := words[len(words)-1]
		library, ok := p.t.engine.library(libraryName)
		if !ok {
			return nil, fmt.Errorf("line %d: unknown template library %q", line, libraryName)
		}
		for _, name := range words[:from] {
			name = strings.ToLower(name)
			if fn, ok := library.Tags[name]; ok {
				p.t.tags[name] = fn
				continue
			}
			if fn, ok := library.Filters[name]; ok {
				p.t.filters[name] = fn
				continue
			}
			return nil, fmt.Errorf("line %d: library %q has no tag or filter %q", line, libraryName, name)
		}
		return nil, nil
	}
	for _, name := range words {
		library, ok := p.t.engine.library(name)
		if !ok {
			if builtinLibraries[name] {
				continue
			}
			return nil, fmt.Errorf("line %d: unknown template library %q", line, name)
		}
		for tag, fn := range library.Tags {
			p.t.tags[tag] = fn
		}
		for filter, fn := range library.Filters {
			p.t.filters[filter] = fn
		}
	}
	return nil, nil
}

// asTags are the tags whose output can be captured with "as name".
var asTags = map[string]bool{
	"url": true, "firstof": true, "now": true, "widthratio": true,
	"trans": true, "translate": true, "static": true,
	"querystring": true, "get_static_prefix": true,
}

// builtinLibraries are Django libraries whose tags are always available here.
var builtinLibraries = map[string]bool{
	"static": true, "i18n": true, "tz": true, "l10n": true, "cache": true,
}

func (p *templateParser) parseTag(name, rest string, line int) ([]node, error) {
	if asTags[name] {
		words, err := splitWords(rest)
		if n := len(words); err == nil && n >= 3 && words[n-2] == "as" {
			inner, err := p.parseTag(name, strings.Join(words[:n-2], " "), line)
			if err != nil {
				return nil, err
			}
			// As in Django, {% url ... as name %} leaves the name empty
			// instead of failing when the route does not exist.
			if len(inner) == 1 {
				if route, ok := inner[0].(urlNode); ok {
					route.silent = true
					inner[0] = route
				}
			}
			return []node{asNode{name: words[n-1], body: inner}}, nil
		}
	}
	switch name {
	case "if":
		return p.parseIf(rest, line)
	case "for":
		return p.parseFor(rest, line)
	case "block":
		blockName := firstField(rest)
		if blockName == "" {
			return nil, fmt.Errorf("line %d: block needs a name", line)
		}
		body, stop, err := p.parseNodes(map[string]bool{"endblock": true})
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(stop, "endblock") {
			return nil, fmt.Errorf("line %d: missing endblock", line)
		}
		block := &blockNode{name: blockName, body: body, line: line}
		p.t.blocks[blockName] = block
		return []node{block}, nil
	case "extends":
		value, err := parseValue(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		literal, ok := sourceExpr(value).(literalExpr)
		if !ok {
			return nil, fmt.Errorf("line %d: extends needs a literal template name", line)
		}
		parent, ok := literal.value.(string)
		if !ok {
			return nil, fmt.Errorf("line %d: extends needs a string", line)
		}
		if parent, err = resolveTemplateName(p.t.name, parent); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		p.t.extends = parent
		return nil, nil
	case "include":
		include, err := p.parseInclude(rest, line)
		if err != nil {
			return nil, err
		}
		return []node{include}, nil
	case "with":
		with, err := p.parseWith(rest, line)
		if err != nil {
			return nil, err
		}
		return []node{with}, nil
	case "spaceless":
		body, stop, err := p.parseNodes(map[string]bool{"endspaceless": true})
		if err != nil {
			return nil, err
		}
		if stop != "endspaceless" {
			return nil, fmt.Errorf("line %d: missing endspaceless", line)
		}
		return []node{spacelessNode{body: body, line: line}}, nil
	case "autoescape":
		on := true
		switch strings.TrimSpace(rest) {
		case "on":
			on = true
		case "off":
			on = false
		default:
			return nil, fmt.Errorf("line %d: autoescape needs on or off", line)
		}
		body, stop, err := p.parseNodes(map[string]bool{"endautoescape": true})
		if err != nil {
			return nil, err
		}
		if stop != "endautoescape" {
			return nil, fmt.Errorf("line %d: missing endautoescape", line)
		}
		return []node{autoescapeNode{on: on, body: body, line: line}}, nil
	case "now":
		return []node{nowNode{pattern: unquote(rest), line: line}}, nil
	case "firstof":
		words, err := splitWords(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		values := make([]expr, len(words))
		for i, word := range words {
			value, err := parseValue(word)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			values[i] = value
		}
		return []node{firstOfNode{values: values, line: line}}, nil
	case "cycle":
		cycle, err := p.parseCycle(rest, line)
		if err != nil {
			return nil, err
		}
		p.lastCycle = cycle
		if cycle.name != "" {
			if p.namedCycles == nil {
				p.namedCycles = make(map[string]*cycleNode)
			}
			p.namedCycles[cycle.name] = cycle
		}
		return []node{cycle}, nil
	case "resetcycle":
		target := p.lastCycle
		if name := strings.TrimSpace(rest); name != "" {
			target = p.namedCycles[name]
		}
		if target == nil {
			return nil, fmt.Errorf("line %d: resetcycle has no matching cycle", line)
		}
		return []node{resetCycleNode{cycle: target}}, nil
	case "get_static_prefix":
		return []node{staticNode{value: compileExpr(literalExpr{value: ""}), line: line}}, nil
	case "get_media_prefix":
		return []node{mediaPrefixNode{}}, nil
	case "partialdef":
		return p.parsePartialDef(rest, line)
	case "partial":
		words, err := splitWords(rest)
		if err != nil || len(words) != 1 {
			return nil, fmt.Errorf("line %d: partial needs one name", line)
		}
		return []node{partialNode{name: words[0], line: line}}, nil
	case "querystring":
		words, err := splitWords(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		query := queryStringNode{line: line}
		for _, word := range words {
			key, value, ok := strings.Cut(word, "=")
			if !ok || key == "" {
				return nil, fmt.Errorf("line %d: querystring expects name=value, got %q", line, word)
			}
			parsed, err := parseFilteredValue(value)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			query.values = append(query.values, keyValue{key: key, value: parsed})
		}
		return []node{query}, nil
	case "widthratio":
		words, err := splitWords(rest)
		if err != nil || len(words) != 3 {
			return nil, fmt.Errorf("line %d: widthratio needs value max width", line)
		}
		value, err := parseValue(words[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		maximum, err := parseValue(words[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		width, err := parseValue(words[2])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		return []node{widthRatioNode{value: value, max: maximum, width: width, line: line}}, nil
	case "templatetag":
		kind := strings.TrimSpace(rest)
		allowed := map[string]string{
			"openblock": "{%", "closeblock": "%}", "openvariable": "{{", "closevariable": "}}",
			"openbrace": "{", "closebrace": "}", "opencomment": "{#", "closecomment": "#}",
		}
		value, ok := allowed[kind]
		if !ok {
			return nil, fmt.Errorf("line %d: unknown templatetag %q", line, kind)
		}
		return []node{templateTagNode{kind: value, line: line}}, nil
	case "ifchanged":
		words, err := splitWords(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		values := make([]expr, len(words))
		for i, word := range words {
			value, err := parseValue(word)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			values[i] = value
		}
		body, stop, err := p.parseNodes(map[string]bool{"else": true, "endifchanged": true})
		if err != nil {
			return nil, err
		}
		var elseBody []node
		if stop == "else" {
			elseBody, stop, err = p.parseNodes(map[string]bool{"endifchanged": true})
			if err != nil {
				return nil, err
			}
		}
		if stop != "endifchanged" {
			return nil, fmt.Errorf("line %d: missing endifchanged", line)
		}
		return []node{&ifChangedNode{values: values, body: body, elseBody: elseBody, line: line}}, nil
	case "filter":
		value, filters, err := parseVariable("x|" + rest)
		if err != nil || len(filters) == 0 {
			return nil, fmt.Errorf("line %d: filter needs at least one filter", line)
		}
		_ = value
		body, stop, err := p.parseNodes(map[string]bool{"endfilter": true})
		if err != nil {
			return nil, err
		}
		if stop != "endfilter" {
			return nil, fmt.Errorf("line %d: missing endfilter", line)
		}
		return []node{filterBlockNode{filters: filters, body: body, line: line}}, nil
	case "lorem":
		words, err := splitWords(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		count := 1
		mode := "w"
		random := false
		for _, word := range words {
			switch {
			case word == "random":
				random = true
			case word == "w" || word == "p" || word == "b":
				mode = word
			default:
				if parsed, err := strconv.Atoi(word); err == nil {
					count = parsed
				}
			}
		}
		return []node{loremNode{count: count, mode: mode, random: random, line: line}}, nil
	case "regroup":
		regroup, err := p.parseRegroup(rest, line)
		if err != nil {
			return nil, err
		}
		return []node{regroup}, nil
	case "cache":
		words, err := splitWords(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if len(words) < 2 {
			return nil, fmt.Errorf("line %d: cache needs key and timeout", line)
		}
		key, err := parseFilteredValue(words[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		timeout, err := parseFilteredValue(words[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		tags := make([]expr, 0, len(words)-2)
		for _, word := range words[2:] {
			tag, err := parseFilteredValue(word)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			tags = append(tags, tag)
		}
		body, stop, err := p.parseNodes(map[string]bool{"endcache": true})
		if err != nil {
			return nil, err
		}
		if stop != "endcache" {
			return nil, fmt.Errorf("line %d: missing endcache", line)
		}
		return []node{cacheNode{key: key, timeout: timeout, tags: tags, body: body, line: line}}, nil
	case "debug":
		return []node{debugNode{}}, nil
	case "url":
		return p.parseURL(rest, line)
	case "csrf_token":
		return []node{csrfNode{line: line}}, nil
	case "blocktranslate", "blocktrans":
		return p.parseBlockTranslate(name, rest, line)
	case "trans", "translate", "localize", "localtime", "timezone", "language",
		"get_current_language", "get_current_timezone", "get_available_languages":
		return p.parseI18nTag(name, rest, line)
	case "static":
		value, err := parseValue(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		return []node{staticNode{value: value, line: line}}, nil
	case "load":
		return p.parseLoad(rest, line)
	case "comment", "raw", "verbatim":
		return nil, nil
	case "":
		return nil, fmt.Errorf("line %d: empty tag", line)
	default:
		if fn, ok := p.t.tags[name]; ok {
			return p.customTagNode(fn, rest, line)
		}
		if fn, ok := p.t.engine.customTag(name); ok {
			return p.customTagNode(fn, rest, line)
		}
		return nil, fmt.Errorf("line %d: unknown tag %q", line, name)
	}
}

func (p *templateParser) parseIf(rest string, line int) ([]node, error) {
	result := &ifNode{line: line}
	condition, err := parseCondition(rest)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	for {
		body, stop, err := p.parseNodes(map[string]bool{"elif": true, "else": true, "endif": true})
		if err != nil {
			return nil, err
		}
		result.branches = append(result.branches, ifBranch{cond: condition, body: body})
		switch {
		case strings.HasPrefix(stop, "elif"):
			next := strings.TrimSpace(strings.TrimPrefix(stop, "elif"))
			condition, err = parseCondition(next)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
		case stop == "else":
			elseBody, end, err := p.parseNodes(map[string]bool{"endif": true})
			if err != nil {
				return nil, err
			}
			if end != "endif" {
				return nil, fmt.Errorf("line %d: missing endif", line)
			}
			result.elseBody = elseBody
			return []node{*result}, nil
		case stop == "endif":
			return []node{*result}, nil
		default:
			return nil, fmt.Errorf("line %d: missing endif", line)
		}
	}
}

func (p *templateParser) parseFor(rest string, line int) ([]node, error) {
	index := topLevelIndex(rest, " in ")
	if index < 0 {
		return nil, fmt.Errorf("line %d: for needs 'x in sequence'", line)
	}
	namesPart := strings.TrimSpace(rest[:index])
	sequencePart := strings.TrimSpace(rest[index+4:])
	var names []string
	for _, name := range strings.Split(namesPart, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("line %d: invalid loop variable", line)
		}
		names = append(names, name)
	}
	reversed := false
	if trimmed, ok := strings.CutSuffix(sequencePart, " reversed"); ok {
		sequencePart, reversed = strings.TrimSpace(trimmed), true
	}
	sequence, err := parseFilteredValue(sequencePart)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	body, stop, err := p.parseNodes(map[string]bool{"empty": true, "endfor": true})
	if err != nil {
		return nil, err
	}
	var emptyBody []node
	if stop == "empty" {
		emptyBody, stop, err = p.parseNodes(map[string]bool{"endfor": true})
		if err != nil {
			return nil, err
		}
	}
	if stop != "endfor" {
		return nil, fmt.Errorf("line %d: missing endfor", line)
	}
	return []node{forNode{
		names: names, seq: sequence, reversed: reversed, body: body, empty: emptyBody, line: line,
		usesForloop: nodesUseVariable(body, "forloop"),
		needsClear:  len(names) > 1 || nodesSetContext(body),
	}}, nil
}

func exprUsesVariable(expression expr, name string) bool {
	switch typed := sourceExpr(expression).(type) {
	case varExpr:
		return len(typed.path) > 0 && typed.path[0] == name
	case unaryExpr:
		return exprUsesVariable(typed.x, name)
	case binaryExpr:
		return exprUsesVariable(typed.left, name) || exprUsesVariable(typed.right, name)
	case filteredExpr:
		if exprUsesVariable(typed.value, name) {
			return true
		}
		return filterCallsUseVariable(typed.filters, name)
	}
	return false
}

func filterCallsUseVariable(calls []filterCall, name string) bool {
	for _, call := range calls {
		for _, arg := range call.args {
			if exprUsesVariable(arg, name) {
				return true
			}
		}
	}
	return false
}

func keyValuesUseVariable(pairs []keyValue, name string) bool {
	for _, pair := range pairs {
		if exprUsesVariable(pair.value, name) {
			return true
		}
	}
	return false
}

func nodesUseVariable(nodes []node, name string) bool {
	for _, item := range nodes {
		switch typed := item.(type) {
		case varNode:
			if exprUsesVariable(typed.value, name) || filterCallsUseVariable(typed.filters, name) {
				return true
			}
		case ifNode:
			for _, branch := range typed.branches {
				if exprUsesVariable(branch.cond, name) || nodesUseVariable(branch.body, name) {
					return true
				}
			}
			if nodesUseVariable(typed.elseBody, name) {
				return true
			}
		case forNode:
			if exprUsesVariable(typed.seq, name) || nodesUseVariable(typed.body, name) || nodesUseVariable(typed.empty, name) {
				return true
			}
		case *blockNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case includeNode, customTagNode, blockTranslateNode, partialNode:
			// An included template, partial or custom tag receives the loop context.
			return true
		case cacheNode:
			if exprUsesVariable(typed.key, name) || nodesUseVariable(typed.body, name) {
				return true
			}
		case withNode:
			if keyValuesUseVariable(typed.pairs, name) || nodesUseVariable(typed.body, name) {
				return true
			}
		case spacelessNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case autoescapeNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case urlNode:
			if exprUsesVariable(typed.name, name) {
				return true
			}
			for _, arg := range typed.args {
				if exprUsesVariable(arg, name) {
					return true
				}
			}
			if keyValuesUseVariable(typed.kwargs, name) {
				return true
			}
		case queryStringNode:
			if keyValuesUseVariable(typed.values, name) {
				return true
			}
		case transNode:
			if exprUsesVariable(typed.value, name) || exprUsesVariable(typed.context, name) {
				return true
			}
		case localizeNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case localtimeNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case timezoneNode:
			if exprUsesVariable(typed.zone, name) || nodesUseVariable(typed.body, name) {
				return true
			}
		case languageNode:
			if exprUsesVariable(typed.language, name) || nodesUseVariable(typed.body, name) {
				return true
			}
		case staticNode:
			if exprUsesVariable(typed.value, name) {
				return true
			}
		case firstOfNode:
			for _, value := range typed.values {
				if exprUsesVariable(value, name) {
					return true
				}
			}
		case *cycleNode:
			for _, value := range typed.values {
				if exprUsesVariable(value, name) {
					return true
				}
			}
		case widthRatioNode:
			if exprUsesVariable(typed.value, name) || exprUsesVariable(typed.max, name) || exprUsesVariable(typed.width, name) {
				return true
			}
		case *ifChangedNode:
			for _, value := range typed.values {
				if exprUsesVariable(value, name) {
					return true
				}
			}
			if nodesUseVariable(typed.body, name) || nodesUseVariable(typed.elseBody, name) {
				return true
			}
		case asNode:
			if nodesUseVariable(typed.body, name) {
				return true
			}
		case filterBlockNode:
			if filterCallsUseVariable(typed.filters, name) || nodesUseVariable(typed.body, name) {
				return true
			}
		case regroupNode:
			if exprUsesVariable(typed.sequence, name) {
				return true
			}
		}
	}
	return false
}

// nodesSetContext reports whether rendering these nodes can assign a new
// variable in the current context ({% cycle ... as x %} or {% regroup ... as x %}).
func nodesSetContext(nodes []node) bool {
	for _, item := range nodes {
		switch typed := item.(type) {
		case *cycleNode:
			if typed.name != "" {
				return true
			}
		case regroupNode, asNode, blockTranslateNode, partialNode, currentNode:
			return true
		case localizeNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case localtimeNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case timezoneNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case languageNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case customTagNode:
			if typed.assign != "" {
				return true
			}
		case cacheNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case ifNode:
			for _, branch := range typed.branches {
				if nodesSetContext(branch.body) {
					return true
				}
			}
			if nodesSetContext(typed.elseBody) {
				return true
			}
		case *blockNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case spacelessNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case autoescapeNode:
			if nodesSetContext(typed.body) {
				return true
			}
		case *ifChangedNode:
			if nodesSetContext(typed.body) || nodesSetContext(typed.elseBody) {
				return true
			}
		case filterBlockNode:
			if nodesSetContext(typed.body) {
				return true
			}
		}
	}
	return false
}

func (p *templateParser) parseInclude(rest string, line int) (node, error) {
	words, err := splitWords(rest)
	if err != nil || len(words) == 0 {
		return nil, fmt.Errorf("line %d: include needs a template name", line)
	}
	name, err := parseValue(words[0])
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	if literal, ok := sourceExpr(name).(literalExpr); ok {
		if text, ok := literal.value.(string); ok && isRelativeName(text) {
			resolved, err := resolveTemplateName(p.t.name, text)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			name = literalExpr{value: resolved}
		}
	}
	include := includeNode{name: name, line: line}
	for i := 1; i < len(words); i++ {
		switch words[i] {
		case "with":
			i++
			for ; i < len(words) && words[i] != "only"; i++ {
				key, value, ok := strings.Cut(words[i], "=")
				if !ok {
					return nil, fmt.Errorf("line %d: include with expects key=value", line)
				}
				parsed, err := parseFilteredValue(value)
				if err != nil {
					return nil, fmt.Errorf("line %d: %w", line, err)
				}
				include.with = append(include.with, keyValue{key: key, value: parsed})
			}
			i--
		case "only":
			include.only = true
		default:
			return nil, fmt.Errorf("line %d: unexpected %q in include", line, words[i])
		}
	}
	return include, nil
}

func (p *templateParser) parseWith(rest string, line int) (node, error) {
	words, err := splitWords(rest)
	if err != nil || len(words) == 0 {
		return nil, fmt.Errorf("line %d: with needs assignments", line)
	}
	with := withNode{line: line}
	if len(words) == 3 && words[1] == "as" {
		words = []string{words[2] + "=" + words[0]}
	}
	for _, word := range words {
		key, value, ok := strings.Cut(word, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: with expects key=value", line)
		}
		parsed, err := parseFilteredValue(value)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		with.pairs = append(with.pairs, keyValue{key: key, value: parsed})
	}
	body, stop, err := p.parseNodes(map[string]bool{"endwith": true})
	if err != nil {
		return nil, err
	}
	if stop != "endwith" {
		return nil, fmt.Errorf("line %d: missing endwith", line)
	}
	with.body = body
	return with, nil
}

// isIdentifier reports whether text can name a keyword argument.
func isIdentifier(text string) bool {
	for i, r := range text {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return text != ""
}

func (p *templateParser) parseURL(rest string, line int) ([]node, error) {
	words, err := splitWords(rest)
	if err != nil || len(words) == 0 {
		return nil, fmt.Errorf("line %d: url needs a name", line)
	}
	name, err := parseValue(words[0])
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", line, err)
	}
	url := urlNode{name: name, line: line}
	for _, word := range words[1:] {
		if key, value, ok := strings.Cut(word, "="); ok && isIdentifier(key) {
			arg, err := parseFilteredValue(value)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			url.kwargs = append(url.kwargs, keyValue{key: key, value: arg})
			continue
		}
		arg, err := parseValue(word)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		url.args = append(url.args, arg)
	}
	if len(url.args) > 0 && len(url.kwargs) > 0 {
		return nil, fmt.Errorf("line %d: url cannot mix positional and keyword arguments", line)
	}
	return []node{url}, nil
}

func parseFilteredValue(input string) (expr, error) {
	parts := splitTopLevel(input, '|')
	value, err := parseValue(strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, err
	}
	if len(parts) == 1 {
		return value, nil
	}
	var filters []filterCall
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		name, argsText, _ := strings.Cut(part, ":")
		name = strings.TrimSpace(name)
		call := filterCall{name: name, lower: strings.ToLower(name)}
		if strings.TrimSpace(argsText) != "" {
			for _, raw := range splitTopLevel(argsText, ',') {
				arg, err := parseValue(strings.TrimSpace(raw))
				if err != nil {
					return nil, err
				}
				call.args = append(call.args, arg)
			}
		}
		filters = append(filters, call)
	}
	return compileExpr(filteredExpr{value: value, filters: filters}), nil
}

func parseVariable(content string) (expr, []filterCall, error) {
	parts := splitTopLevel(content, '|')
	if len(parts) == 0 {
		return nil, nil, fmt.Errorf("empty variable")
	}
	value, err := parseValue(strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, nil, err
	}
	var filters []filterCall
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		name, argsText, _ := strings.Cut(part, ":")
		name = strings.TrimSpace(name)
		call := filterCall{name: name, lower: strings.ToLower(name)}
		if strings.TrimSpace(argsText) != "" {
			for _, raw := range splitTopLevel(argsText, ',') {
				arg, err := parseValue(strings.TrimSpace(raw))
				if err != nil {
					return nil, nil, err
				}
				call.args = append(call.args, arg)
			}
		}
		filters = append(filters, call)
	}
	return value, filters, nil
}

// splitTopLevel splits on a separator outside quotes and parentheses.
func splitTopLevel(input string, separator byte) []string {
	var parts []string
	depth := 0
	start := 0
	var quote byte
	for i := 0; i < len(input); i++ {
		c := input[i]
		if quote != 0 {
			if c == quote && (i == 0 || input[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
		case separator:
			if depth == 0 {
				parts = append(parts, input[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, input[start:])
	return parts
}

func topLevelIndex(input, keyword string) int {
	if index := strings.Index(input, keyword); index >= 0 {
		return index
	}
	return -1
}

func splitWords(input string) ([]string, error) {
	var words []string
	var current strings.Builder
	var quote byte
	for i := 0; i < len(input); i++ {
		c := input[i]
		if quote != 0 {
			current.WriteByte(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			current.WriteByte(c)
		case ' ', '\t', '\n':
			if current.Len() > 0 {
				words = append(words, current.String())
				current.Reset()
			}
		default:
			current.WriteByte(c)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated string")
	}
	if current.Len() > 0 {
		words = append(words, current.String())
	}
	return words, nil
}
