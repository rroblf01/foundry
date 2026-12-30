package graphql

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

type tokenKind int

const (
	tokenEOF tokenKind = iota
	tokenName
	tokenInt
	tokenFloat
	tokenString
	tokenPunct
	tokenSpread
)

type token struct {
	kind tokenKind
	text string
	pos  int
}

type lexer struct {
	input string
	pos   int
}

func (l *lexer) next() (token, error) {
	for l.pos < len(l.input) {
		c := l.input[l.pos]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' {
			l.pos++
			continue
		}
		if c == '#' {
			for l.pos < len(l.input) && l.input[l.pos] != '\n' {
				l.pos++
			}
			continue
		}
		break
	}
	if l.pos >= len(l.input) {
		return token{kind: tokenEOF, pos: l.pos}, nil
	}
	start := l.pos
	c := l.input[l.pos]
	if strings.HasPrefix(l.input[l.pos:], "...") {
		l.pos += 3
		return token{kind: tokenSpread, text: "...", pos: start}, nil
	}
	if c == '"' {
		if strings.HasPrefix(l.input[l.pos:], `"""`) {
			l.pos += 3
			end := strings.Index(l.input[l.pos:], `"""`)
			if end < 0 {
				return token{}, &ParseError{Message: "unterminated block string", Position: start}
			}
			text := l.input[l.pos : l.pos+end]
			l.pos += end + 3
			return token{kind: tokenString, text: text, pos: start}, nil
		}
		l.pos++
		var builder strings.Builder
		for l.pos < len(l.input) {
			ch := l.input[l.pos]
			l.pos++
			if ch == '"' {
				return token{kind: tokenString, text: builder.String(), pos: start}, nil
			}
			if ch == '\\' {
				if l.pos >= len(l.input) {
					return token{}, &ParseError{Message: "unterminated string escape", Position: l.pos}
				}
				escaped := l.input[l.pos]
				l.pos++
				switch escaped {
				case 'n':
					builder.WriteByte('\n')
				case 'r':
					builder.WriteByte('\r')
				case 't':
					builder.WriteByte('\t')
				case 'b':
					builder.WriteByte('\b')
				case 'f':
					builder.WriteByte('\f')
				case '"', '\\', '/':
					builder.WriteByte(escaped)
				case 'u':
					if l.pos+4 > len(l.input) {
						return token{}, &ParseError{Message: "invalid unicode escape", Position: l.pos}
					}
					code, err := strconv.ParseUint(l.input[l.pos:l.pos+4], 16, 32)
					if err != nil {
						return token{}, &ParseError{Message: "invalid unicode escape", Position: l.pos}
					}
					l.pos += 4
					r := rune(code)
					// Characters beyond the BMP arrive as a surrogate pair.
					if utf16.IsSurrogate(r) && l.pos+6 <= len(l.input) && l.input[l.pos] == '\\' && l.input[l.pos+1] == 'u' {
						if low, err := strconv.ParseUint(l.input[l.pos+2:l.pos+6], 16, 32); err == nil {
							if pair := utf16.DecodeRune(r, rune(low)); pair != unicode.ReplacementChar {
								r = pair
								l.pos += 6
							}
						}
					}
					builder.WriteRune(r)
				default:
					builder.WriteByte(escaped)
				}
				continue
			}
			builder.WriteByte(ch)
		}
		return token{}, &ParseError{Message: "unterminated string", Position: start}
	}
	if isNameStart(rune(c)) {
		l.pos++
		for l.pos < len(l.input) && isNameContinue(rune(l.input[l.pos])) {
			l.pos++
		}
		return token{kind: tokenName, text: l.input[start:l.pos], pos: start}, nil
	}
	if (c >= '0' && c <= '9') || (c == '-' && l.pos+1 < len(l.input) && l.input[l.pos+1] >= '0' && l.input[l.pos+1] <= '9') {
		l.pos++
		isFloat := false
		for l.pos < len(l.input) {
			ch := l.input[l.pos]
			if ch >= '0' && ch <= '9' {
				l.pos++
				continue
			}
			if ch == '.' || ch == 'e' || ch == 'E' || ch == '+' || ch == '-' {
				if ch == '.' {
					isFloat = true
				}
				l.pos++
				continue
			}
			break
		}
		kind := tokenInt
		if isFloat || strings.ContainsAny(l.input[start:l.pos], ".eE") {
			kind = tokenFloat
		}
		return token{kind: kind, text: l.input[start:l.pos], pos: start}, nil
	}
	if strings.ContainsRune("{}()[]:=!$@|", rune(c)) {
		l.pos++
		return token{kind: tokenPunct, text: string(c), pos: start}, nil
	}
	return token{}, &ParseError{Message: fmt.Sprintf("unexpected character %q", c), Position: start}
}

func isNameStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isNameContinue(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

type parser struct {
	tokens     []token
	pos        int
	depth      int
	valueDepth int
}

const maxGraphQLDepth = 64

func parseDocument(source string) ([]*operation, map[string]*fragment, error) {
	p := &parser{}
	lex := &lexer{input: source}
	for {
		tok, err := lex.next()
		if err != nil {
			return nil, nil, err
		}
		p.tokens = append(p.tokens, tok)
		if tok.kind == tokenEOF {
			break
		}
	}
	var operations []*operation
	fragments := make(map[string]*fragment)
	for !p.atEOF() {
		tok := p.peek()
		if tok.kind == tokenPunct && tok.text == "{" {
			selection, err := p.parseSelectionSet()
			if err != nil {
				return nil, nil, err
			}
			operations = append(operations, &operation{kind: "query", name: "", variables: nil, selection: selection})
			continue
		}
		if tok.kind == tokenName && tok.text == "fragment" {
			frag, err := p.parseFragmentDefinition()
			if err != nil {
				return nil, nil, err
			}
			fragments[frag.Name] = frag
			continue
		}
		if tok.kind == tokenName && (tok.text == "query" || tok.text == "mutation" || tok.text == "subscription") {
			op, err := p.parseOperation()
			if err != nil {
				return nil, nil, err
			}
			if op.kind == "subscription" {
				return nil, nil, &ParseError{Message: "subscriptions are not supported", Position: tok.pos}
			}
			operations = append(operations, op)
			continue
		}
		return nil, nil, &ParseError{Message: fmt.Sprintf("unexpected token %q", tok.text), Position: tok.pos}
	}
	return operations, fragments, nil
}

type variableDef struct {
	Name         string
	Type         Type
	DefaultValue any
	HasDefault   bool
}

type operation struct {
	kind      string
	name      string
	variables []variableDef
	selection []selection
}

type fragment struct {
	Name          string
	TypeCondition string
	Selection     []selection
}

type selection struct {
	field    *fieldSelection
	fragment string
	// directives belong to the named fragment spread.
	directives []directive
	inline     *inlineFragment
}

type fieldSelection struct {
	alias      string
	name       string
	args       map[string]value
	directives []directive
	selection  []selection
}

type inlineFragment struct {
	typeCondition string
	directives    []directive
	selection     []selection
}

type directive struct {
	name string
	args map[string]value
}

type valueKind int

const (
	valueNull valueKind = iota
	valueVariable
	valueString
	valueInt
	valueFloat
	valueBool
	valueEnum
	valueList
	valueObject
)

type value struct {
	kind   valueKind
	text   string
	list   []value
	object map[string]value
}

func (p *parser) peek() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokenEOF}
	}
	return p.tokens[p.pos]
}

func (p *parser) next() token {
	tok := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *parser) atEOF() bool { return p.peek().kind == tokenEOF }

func (p *parser) expectPunct(text string) error {
	tok := p.next()
	if tok.kind != tokenPunct || tok.text != text {
		return &ParseError{Message: fmt.Sprintf("expected %q, got %q", text, tok.text), Position: tok.pos}
	}
	return nil
}

func (p *parser) expectName() (string, error) {
	tok := p.next()
	if tok.kind != tokenName {
		return "", &ParseError{Message: fmt.Sprintf("expected name, got %q", tok.text), Position: tok.pos}
	}
	return tok.text, nil
}

func (p *parser) parseOperation() (*operation, error) {
	kindTok := p.next()
	op := &operation{kind: kindTok.text}
	if p.peek().kind == tokenName {
		op.name = p.next().text
	}
	if p.peek().kind == tokenPunct && p.peek().text == "(" {
		vars, err := p.parseVariableDefinitions()
		if err != nil {
			return nil, err
		}
		op.variables = vars
	}
	if err := p.skipDirectives(); err != nil {
		return nil, err
	}
	selection, err := p.parseSelectionSet()
	if err != nil {
		return nil, err
	}
	op.selection = selection
	return op, nil
}

func (p *parser) parseFragmentDefinition() (*fragment, error) {
	p.next() // fragment
	name, err := p.expectName()
	if err != nil {
		return nil, err
	}
	if name == "on" {
		return nil, &ParseError{Message: "fragment name cannot be on", Position: p.peek().pos}
	}
	on, err := p.expectName()
	if err != nil || on != "on" {
		return nil, &ParseError{Message: "expected on in fragment definition", Position: p.peek().pos}
	}
	condition, err := p.expectName()
	if err != nil {
		return nil, err
	}
	if err := p.skipDirectives(); err != nil {
		return nil, err
	}
	selection, err := p.parseSelectionSet()
	if err != nil {
		return nil, err
	}
	return &fragment{Name: name, TypeCondition: condition, Selection: selection}, nil
}

func (p *parser) parseVariableDefinitions() ([]variableDef, error) {
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	var out []variableDef
	for {
		if p.peek().kind == tokenPunct && p.peek().text == ")" {
			p.next()
			return out, nil
		}
		if err := p.expectPunct("$"); err != nil {
			return nil, err
		}
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct(":"); err != nil {
			return nil, err
		}
		typ, err := p.parseType()
		if err != nil {
			return nil, err
		}
		def := variableDef{Name: name, Type: typ}
		if p.peek().kind == tokenPunct && p.peek().text == "=" {
			p.next()
			val, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			def.DefaultValue = literalValue(val)
			def.HasDefault = true
		}
		if err := p.skipDirectives(); err != nil {
			return nil, err
		}
		out = append(out, def)
	}
}

// enterValue bounds the recursion of nested list and object literals and types.
func (p *parser) enterValue() error {
	if p.valueDepth >= maxGraphQLDepth {
		return &ParseError{Message: "value nesting too deep", Position: p.peek().pos}
	}
	p.valueDepth++
	return nil
}

func (p *parser) parseType() (Type, error) {
	if err := p.enterValue(); err != nil {
		return nil, err
	}
	defer func() { p.valueDepth-- }()
	var base Type
	if p.peek().kind == tokenPunct && p.peek().text == "[" {
		p.next()
		inner, err := p.parseType()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct("]"); err != nil {
			return nil, err
		}
		base = List(inner)
	} else {
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		base = typeByName(name)
	}
	if p.peek().kind == tokenPunct && p.peek().text == "!" {
		p.next()
		base = NonNull(base)
	}
	return base, nil
}

func typeByName(name string) Type {
	switch name {
	case "String":
		return String
	case "Int":
		return Int
	case "Float":
		return Float
	case "Boolean":
		return Boolean
	case "ID":
		return ID
	default:
		return &namedType{name}
	}
}

func (p *parser) parseSelectionSet() ([]selection, error) {
	if p.depth >= maxGraphQLDepth {
		return nil, &ParseError{Message: "selection set nesting too deep", Position: p.peek().pos}
	}
	p.depth++
	defer func() { p.depth-- }()
	if err := p.expectPunct("{"); err != nil {
		return nil, err
	}
	var out []selection
	for {
		if p.peek().kind == tokenPunct && p.peek().text == "}" {
			p.next()
			return out, nil
		}
		if p.atEOF() {
			return nil, &ParseError{Message: "unterminated selection set", Position: p.peek().pos}
		}
		if p.peek().kind == tokenSpread {
			p.next()
			if p.peek().kind == tokenName && p.peek().text != "on" {
				name, _ := p.expectName()
				directives, err := p.parseDirectives()
				if err != nil {
					return nil, err
				}
				out = append(out, selection{fragment: name, directives: directives})
				continue
			}
			cond := ""
			if p.peek().kind == tokenName && p.peek().text == "on" {
				p.next()
				name, err := p.expectName()
				if err != nil {
					return nil, err
				}
				cond = name
			}
			directives, err := p.parseDirectives()
			if err != nil {
				return nil, err
			}
			sub, err := p.parseSelectionSet()
			if err != nil {
				return nil, err
			}
			out = append(out, selection{inline: &inlineFragment{typeCondition: cond, directives: directives, selection: sub}})
			continue
		}
		field, err := p.parseFieldSelection()
		if err != nil {
			return nil, err
		}
		out = append(out, selection{field: field})
	}
}

func (p *parser) parseFieldSelection() (*fieldSelection, error) {
	first, err := p.expectName()
	if err != nil {
		return nil, err
	}
	field := &fieldSelection{name: first}
	if p.peek().kind == tokenPunct && p.peek().text == ":" {
		p.next()
		field.alias = first
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		field.name = name
	}
	if p.peek().kind == tokenPunct && p.peek().text == "(" {
		args, err := p.parseArguments()
		if err != nil {
			return nil, err
		}
		field.args = args
	}
	directives, err := p.parseDirectives()
	if err != nil {
		return nil, err
	}
	field.directives = directives
	if p.peek().kind == tokenPunct && p.peek().text == "{" {
		sub, err := p.parseSelectionSet()
		if err != nil {
			return nil, err
		}
		field.selection = sub
	}
	return field, nil
}

func (p *parser) parseArguments() (map[string]value, error) {
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	out := make(map[string]value)
	for {
		if p.peek().kind == tokenPunct && p.peek().text == ")" {
			p.next()
			return out, nil
		}
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		if err := p.expectPunct(":"); err != nil {
			return nil, err
		}
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		out[name] = val
	}
}

func (p *parser) parseDirectives() ([]directive, error) {
	var out []directive
	for p.peek().kind == tokenPunct && p.peek().text == "@" {
		p.next()
		name, err := p.expectName()
		if err != nil {
			return nil, err
		}
		dir := directive{name: name}
		if p.peek().kind == tokenPunct && p.peek().text == "(" {
			args, err := p.parseArguments()
			if err != nil {
				return nil, err
			}
			dir.args = args
		}
		out = append(out, dir)
	}
	return out, nil
}

func (p *parser) skipDirectives() error {
	_, err := p.parseDirectives()
	return err
}

func (p *parser) parseValue() (value, error) {
	if err := p.enterValue(); err != nil {
		return value{}, err
	}
	defer func() { p.valueDepth-- }()
	tok := p.next()
	switch tok.kind {
	case tokenPunct:
		if tok.text == "$" {
			name, err := p.expectName()
			if err != nil {
				return value{}, err
			}
			return value{kind: valueVariable, text: name}, nil
		}
		if tok.text == "[" {
			var items []value
			for !(p.peek().kind == tokenPunct && p.peek().text == "]") {
				item, err := p.parseValue()
				if err != nil {
					return value{}, err
				}
				items = append(items, item)
			}
			p.next()
			return value{kind: valueList, list: items}, nil
		}
		if tok.text == "{" {
			fields := make(map[string]value)
			for !(p.peek().kind == tokenPunct && p.peek().text == "}") {
				name, err := p.expectName()
				if err != nil {
					return value{}, err
				}
				if err := p.expectPunct(":"); err != nil {
					return value{}, err
				}
				item, err := p.parseValue()
				if err != nil {
					return value{}, err
				}
				fields[name] = item
			}
			p.next()
			return value{kind: valueObject, object: fields}, nil
		}
		return value{}, &ParseError{Message: fmt.Sprintf("unexpected %q in value", tok.text), Position: tok.pos}
	case tokenString:
		return value{kind: valueString, text: tok.text}, nil
	case tokenInt:
		return value{kind: valueInt, text: tok.text}, nil
	case tokenFloat:
		return value{kind: valueFloat, text: tok.text}, nil
	case tokenName:
		switch tok.text {
		case "true", "false":
			return value{kind: valueBool, text: tok.text}, nil
		case "null":
			return value{kind: valueNull}, nil
		default:
			return value{kind: valueEnum, text: tok.text}, nil
		}
	default:
		return value{}, &ParseError{Message: fmt.Sprintf("unexpected token %q in value", tok.text), Position: tok.pos}
	}
}

func literalValue(v value) any {
	value, _ := evalValue(v, nil)
	return value
}
