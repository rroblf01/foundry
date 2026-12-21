package templates

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// safeString is HTML that must not be escaped again.
type safeString string

type expr interface{}

type literalExpr struct{ value any }
type varExpr struct{ path []string }
type unaryExpr struct {
	op string
	x  expr
}
type binaryExpr struct {
	op    string
	left  expr
	right expr
}

type filteredExpr struct {
	value   expr
	filters []filterCall
}

type argKind int

const (
	argEOF argKind = iota
	argIdent
	argNumber
	argString
	argPunct
)

type argToken struct {
	kind  argKind
	text  string
	value any
}

func lexArgs(input string) ([]argToken, error) {
	var tokens []argToken
	for i := 0; i < len(input); {
		c := input[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '\'' || c == '"':
			quote := c
			i++
			var b strings.Builder
			closed := false
			for i < len(input) {
				if input[i] == quote {
					i++
					closed = true
					break
				}
				if input[i] == '\\' && i+1 < len(input) {
					b.WriteByte(input[i+1])
					i += 2
					continue
				}
				b.WriteByte(input[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("templates: unterminated string")
			}
			tokens = append(tokens, argToken{kind: argString, text: b.String(), value: b.String()})
		case c >= '0' && c <= '9':
			start := i
			for i < len(input) && (input[i] >= '0' && input[i] <= '9' || input[i] == '.') {
				i++
			}
			text := input[start:i]
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, err
			}
			if !strings.Contains(text, ".") {
				n, _ := strconv.ParseInt(text, 10, 64)
				tokens = append(tokens, argToken{kind: argNumber, text: text, value: n})
			} else {
				tokens = append(tokens, argToken{kind: argNumber, text: text, value: value})
			}
		case isNameStart(c):
			start := i
			for i < len(input) && (isNamePart(input[i]) || input[i] == '.') {
				i++
			}
			tokens = append(tokens, argToken{kind: argIdent, text: input[start:i]})
		case c == '"' || c == '\'':
			// unreachable, handled above
			i++
		default:
			two := ""
			if i+1 < len(input) {
				two = input[i : i+2]
			}
			switch two {
			case "==", "!=", "<=", ">=", "<>":
				tokens = append(tokens, argToken{kind: argPunct, text: two})
				i += 2
			default:
				if strings.ContainsRune("()<>|=,:", rune(c)) {
					tokens = append(tokens, argToken{kind: argPunct, text: string(c)})
					i++
					continue
				}
				return nil, fmt.Errorf("templates: unexpected character %q", c)
			}
		}
	}
	tokens = append(tokens, argToken{kind: argEOF})
	return tokens, nil
}

func isNameStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isNamePart(c byte) bool {
	return isNameStart(c) || c >= '0' && c <= '9'
}

type exprParser struct {
	tokens []argToken
	pos    int
}

func parseCondition(input string) (expr, error) {
	tokens, err := lexArgs(input)
	if err != nil {
		return nil, err
	}
	p := &exprParser{tokens: tokens}
	result, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.current().kind != argEOF {
		return nil, fmt.Errorf("templates: unexpected %q in condition", p.current().text)
	}
	return result, nil
}

func parseValue(input string) (expr, error) {
	tokens, err := lexArgs(input)
	if err != nil {
		return nil, err
	}
	p := &exprParser{tokens: tokens}
	result, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.current().kind != argEOF {
		return nil, fmt.Errorf("templates: unexpected %q", p.current().text)
	}
	return result, nil
}

func (p *exprParser) current() argToken {
	if p.pos >= len(p.tokens) {
		return argToken{kind: argEOF}
	}
	return p.tokens[p.pos]
}

func (p *exprParser) advance() argToken {
	tok := p.current()
	p.pos++
	return tok
}

func (p *exprParser) keyword(word string) bool {
	tok := p.current()
	return tok.kind == argIdent && strings.EqualFold(tok.text, word)
}

func (p *exprParser) accept(word string) bool {
	if p.keyword(word) {
		p.advance()
		return true
	}
	return false
}

func (p *exprParser) or() (expr, error) {
	left, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.accept("or") {
		right, err := p.and()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: "or", left: left, right: right}
	}
	return left, nil
}

func (p *exprParser) and() (expr, error) {
	left, err := p.not()
	if err != nil {
		return nil, err
	}
	for p.accept("and") {
		right, err := p.not()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: "and", left: left, right: right}
	}
	return left, nil
}

func (p *exprParser) not() (expr, error) {
	if p.accept("not") {
		value, err := p.not()
		if err != nil {
			return nil, err
		}
		return unaryExpr{op: "not", x: value}, nil
	}
	return p.comparison()
}

func (p *exprParser) comparison() (expr, error) {
	left, err := p.additive()
	if err != nil {
		return nil, err
	}
	for {
		tok := p.current()
		op := ""
		switch {
		case tok.kind == argPunct && (tok.text == "==" || tok.text == "!=" || tok.text == "<>" ||
			tok.text == "<" || tok.text == "<=" || tok.text == ">" || tok.text == ">="):
			op = tok.text
			p.advance()
		case p.accept("in"):
			op = "in"
		case p.keyword("not"):
			save := p.pos
			p.advance()
			if p.accept("in") {
				op = "not in"
			} else {
				p.pos = save
				return left, nil
			}
		case p.accept("is"):
			op = "is"
			if p.accept("not") {
				op = "is not"
			}
		default:
			return left, nil
		}
		right, err := p.additive()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: op, left: left, right: right}
	}
}

func (p *exprParser) additive() (expr, error) {
	left, err := p.primary()
	if err != nil {
		return nil, err
	}
	for p.current().kind == argPunct && (p.current().text == "+" || p.current().text == "-") {
		op := p.advance().text
		right, err := p.primary()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *exprParser) primary() (expr, error) {
	tok := p.current()
	switch tok.kind {
	case argString:
		p.advance()
		return literalExpr{value: tok.value}, nil
	case argNumber:
		p.advance()
		return literalExpr{value: tok.value}, nil
	case argIdent:
		p.advance()
		lower := strings.ToLower(tok.text)
		switch lower {
		case "true":
			return literalExpr{value: true}, nil
		case "false":
			return literalExpr{value: false}, nil
		case "none", "null":
			return literalExpr{value: nil}, nil
		}
		return varExpr{path: strings.Split(tok.text, ".")}, nil
	case argPunct:
		if tok.text == "(" {
			p.advance()
			value, err := p.or()
			if err != nil {
				return nil, err
			}
			if p.current().kind != argPunct || p.current().text != ")" {
				return nil, fmt.Errorf("templates: expected )")
			}
			p.advance()
			return value, nil
		}
	}
	return nil, fmt.Errorf("templates: unexpected %q in expression", tok.text)
}

// eval evaluates an expression against the rendering context.
func eval(expression expr, state *renderState, ctx *context) (any, error) {
	switch typed := expression.(type) {
	case literalExpr:
		return typed.value, nil
	case varExpr:
		return resolvePath(typed.path, state, ctx)
	case unaryExpr:
		value, err := eval(typed.x, state, ctx)
		if err != nil {
			return nil, err
		}
		if typed.op == "not" {
			return !truthy(value), nil
		}
		return value, nil
	case binaryExpr:
		return evalBinary(typed, state, ctx)
	case filteredExpr:
		value, err := eval(typed.value, state, ctx)
		if err != nil {
			return nil, err
		}
		for _, call := range typed.filters {
			value, err = applyFilter(value, call, state, ctx)
			if err != nil {
				return nil, err
			}
		}
		return value, nil
	case nil:
		return nil, nil
	}
	return nil, fmt.Errorf("templates: unknown expression %T", expression)
}

func evalBinary(binary binaryExpr, state *renderState, ctx *context) (any, error) {
	if binary.op == "and" || binary.op == "or" {
		left, err := eval(binary.left, state, ctx)
		if err != nil {
			return nil, err
		}
		if binary.op == "and" && !truthy(left) {
			return false, nil
		}
		if binary.op == "or" && truthy(left) {
			return true, nil
		}
		right, err := eval(binary.right, state, ctx)
		if err != nil {
			return nil, err
		}
		return truthy(right), nil
	}
	left, err := eval(binary.left, state, ctx)
	if err != nil {
		return nil, err
	}
	right, err := eval(binary.right, state, ctx)
	if err != nil {
		return nil, err
	}

	switch binary.op {
	case "in", "not in":
		contains := containsValue(right, left)
		if binary.op == "not in" {
			return !contains, nil
		}
		return contains, nil
	case "is", "is not":
		equal := valuesEqual(left, right)
		if binary.op == "is not" {
			return !equal, nil
		}
		return equal, nil
	case "==":
		return valuesEqual(left, right), nil
	case "!=", "<>":
		return !valuesEqual(left, right), nil
	case "<", "<=", ">", ">=":
		return compare(left, right, binary.op), nil
	case "+":
		return arithmetic("+", left, right), nil
	case "-":
		return arithmetic("-", left, right), nil
	}
	return nil, fmt.Errorf("templates: unknown operator %q", binary.op)
}

func resolvePath(path []string, state *renderState, ctx *context) (any, error) {
	if len(path) == 0 {
		return nil, nil
	}
	// block.super renders the parent block.
	if len(path) == 2 && path[0] == "block" && path[1] == "super" {
		if len(state.frames) == 0 {
			return safeString(""), nil
		}
		frame := state.frames[len(state.frames)-1]
		if frame.index+1 >= len(frame.chain) {
			return safeString(""), nil
		}
		var buffer strings.Builder
		if err := renderBlockChain(state, ctx, &buffer, frame.chain, frame.index+1); err != nil {
			return nil, err
		}
		return safeString(buffer.String()), nil
	}
	value, ok := ctx.get(path[0])
	if !ok {
		return nil, nil
	}
	for _, segment := range path[1:] {
		value = access(value, segment)
	}
	return value, nil
}

func access(value any, segment string) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		// Check pointer-receiver methods before dereferencing so templates can
		// call methods such as form.AsDiv or form.BoundFields.
		if rv.Kind() == reflect.Pointer {
			if method := rv.MethodByName(segment); method.IsValid() {
				return callMethod(method)
			}
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		keyType := rv.Type().Key()
		var key reflect.Value
		switch keyType.Kind() {
		case reflect.String:
			key = reflect.ValueOf(segment).Convert(keyType)
		default:
			if number, err := strconv.Atoi(segment); err == nil {
				key = reflect.ValueOf(number).Convert(keyType)
			}
		}
		if key.IsValid() {
			found := rv.MapIndex(key)
			if found.IsValid() {
				return found.Interface()
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		if index, err := strconv.Atoi(segment); err == nil && index >= 0 && index < rv.Len() {
			return rv.Index(index).Interface()
		}
		return nil
	case reflect.Struct:
		fieldIndex, state := structFieldIndex(rv.Type(), segment)
		if state == fieldFound {
			field := rv.Field(fieldIndex)
			if field.CanInterface() {
				return field.Interface()
			}
		} else if state == fieldUnknown {
			field := rv.FieldByName(segment)
			if field.IsValid() && field.CanInterface() {
				return field.Interface()
			}
		}
		method := rv.MethodByName(segment)
		if method.IsValid() {
			return callMethod(method)
		}
		return nil
	}
	_ = stateUnused
	return nil
}

type structFieldCache struct {
	fields sync.Map // string -> int (negative means no field)
}

var structFieldCaches sync.Map // reflect.Type -> *structFieldCache

const (
	fieldUnknown = iota
	fieldFound
	fieldMiss
)

// structFieldIndex resolves a direct exported struct field through a cached
// sync.Map. Promoted fields are left to reflect so FieldByName's
// nil-embedded-pointer behavior is preserved.
func structFieldIndex(t reflect.Type, name string) (int, int) {
	entry, ok := structFieldCaches.Load(t)
	if !ok {
		candidate := &structFieldCache{}
		entry, _ = structFieldCaches.LoadOrStore(t, candidate)
	}
	cache := entry.(*structFieldCache)
	if value, ok := cache.fields.Load(name); ok {
		index := value.(int)
		if index < 0 {
			return 0, fieldMiss
		}
		return index, fieldFound
	}
	field, found := t.FieldByName(name)
	if !found {
		cache.fields.Store(name, -1)
		return 0, fieldMiss
	}
	if len(field.Index) != 1 || field.PkgPath != "" {
		return 0, fieldUnknown
	}
	index := field.Index[0]
	cache.fields.Store(name, index)
	return index, fieldFound
}

var stateUnused = 0

func callMethod(method reflect.Value) any {
	if method.Type().NumIn() != 0 {
		return nil
	}
	results := method.Call(nil)
	if len(results) == 0 {
		return nil
	}
	if len(results) == 2 && !results[1].IsNil() {
		return nil
	}
	return results[0].Interface()
}

func truthy(value any) bool {
	if value == nil {
		return false
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Bool:
		return rv.Bool()
	case reflect.String:
		return rv.Len() > 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() != 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() != 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() != 0
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() > 0
	}
	return true
}

func valuesEqual(left, right any) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if l, ok := number(left); ok {
		if r, ok := number(right); ok {
			return l == r
		}
	}
	ls, ok1 := left.(string)
	rs, ok2 := right.(string)
	if ok1 && ok2 {
		return ls == rs
	}
	return reflect.DeepEqual(left, right)
}

func containsValue(container, needle any) bool {
	if container == nil {
		return false
	}
	if text, ok := container.(string); ok {
		return strings.Contains(text, fmt.Sprint(needle))
	}
	rv := reflect.ValueOf(container)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		for i := 0; i < rv.Len(); i++ {
			if valuesEqual(rv.Index(i).Interface(), needle) {
				return true
			}
		}
	case reflect.Map:
		for _, key := range rv.MapKeys() {
			if valuesEqual(key.Interface(), needle) {
				return true
			}
		}
	}
	return false
}

func number(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	}
	return 0, false
}

func compare(left, right any, op string) bool {
	if l, ok := number(left); ok {
		if r, ok := number(right); ok {
			switch op {
			case "<":
				return l < r
			case "<=":
				return l <= r
			case ">":
				return l > r
			case ">=":
				return l >= r
			}
		}
	}
	ls, ok1 := left.(string)
	rs, ok2 := right.(string)
	if ok1 && ok2 {
		switch op {
		case "<":
			return ls < rs
		case "<=":
			return ls <= rs
		case ">":
			return ls > rs
		case ">=":
			return ls >= rs
		}
	}
	return false
}

func arithmetic(op string, left, right any) any {
	l, ok1 := number(left)
	r, ok2 := number(right)
	if !ok1 || !ok2 {
		return nil
	}
	if op == "-" {
		return l - r
	}
	return l + r
}
