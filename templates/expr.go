package templates

import (
	"fmt"
	"github.com/rroblf01/foundry/v3/timezone"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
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

// compiledExpr wraps an expression with a precompiled evaluator. The original
// expression is kept for parse-time variable analysis.
type compiledExpr struct {
	fn     func(*renderState, *context) (any, error)
	source expr
}

func compileExpr(expression expr) expr {
	if expression == nil {
		return nil
	}
	if compiled, ok := expression.(compiledExpr); ok {
		return compiled
	}
	switch typed := expression.(type) {
	case literalExpr:
		value := typed.value
		return compiledExpr{source: typed, fn: func(*renderState, *context) (any, error) {
			return value, nil
		}}
	case varExpr:
		return compiledExpr{source: typed, fn: compileVar(typed.path)}
	case unaryExpr:
		inner := compileExpr(typed.x)
		if typed.op == "not" {
			return compiledExpr{source: typed, fn: func(state *renderState, ctx *context) (any, error) {
				value, err := eval(inner, state, ctx)
				if err != nil {
					return nil, err
				}
				return !truthy(value), nil
			}}
		}
		return compiledExpr{source: typed, fn: func(state *renderState, ctx *context) (any, error) {
			return eval(inner, state, ctx)
		}}
	case binaryExpr:
		return compileBinary(typed)
	case filteredExpr:
		return compileFiltered(typed)
	}
	return expression
}

func compileVar(path []string) func(*renderState, *context) (any, error) {
	if len(path) == 2 && path[0] == "block" && path[1] == "super" {
		return func(state *renderState, ctx *context) (any, error) {
			return resolvePath(path, state, ctx)
		}
	}
	if len(path) == 0 {
		return func(*renderState, *context) (any, error) { return nil, nil }
	}
	root := path[0]
	segments := append([]string(nil), path[1:]...)
	return func(state *renderState, ctx *context) (any, error) {
		value, ok := ctx.get(root)
		if !ok {
			return nil, nil
		}
		for _, segment := range segments {
			value = access(value, segment)
		}
		return value, nil
	}
}

func compileBinary(binary binaryExpr) compiledExpr {
	left := compileExpr(binary.left)
	right := compileExpr(binary.right)
	switch binary.op {
	case "and":
		return compiledExpr{source: binary, fn: func(state *renderState, ctx *context) (any, error) {
			value, err := eval(left, state, ctx)
			if err != nil || !truthy(value) {
				return false, err
			}
			value, err = eval(right, state, ctx)
			if err != nil {
				return nil, err
			}
			return truthy(value), nil
		}}
	case "or":
		return compiledExpr{source: binary, fn: func(state *renderState, ctx *context) (any, error) {
			value, err := eval(left, state, ctx)
			if err != nil || truthy(value) {
				if err != nil {
					return nil, err
				}
				return true, nil
			}
			value, err = eval(right, state, ctx)
			if err != nil {
				return nil, err
			}
			return truthy(value), nil
		}}
	case "==", "!=", "<>", "<", "<=", ">", ">=", "in", "not in", "is", "is not":
		op := binary.op
		return compiledExpr{source: binary, fn: func(state *renderState, ctx *context) (any, error) {
			leftValue, err := eval(left, state, ctx)
			if err != nil {
				return nil, err
			}
			rightValue, err := eval(right, state, ctx)
			if err != nil {
				return nil, err
			}
			switch op {
			case "in":
				return containsValue(rightValue, leftValue), nil
			case "not in":
				return !containsValue(rightValue, leftValue), nil
			case "is":
				return valuesEqual(leftValue, rightValue), nil
			case "is not":
				return !valuesEqual(leftValue, rightValue), nil
			case "==":
				return valuesEqual(leftValue, rightValue), nil
			case "!=", "<>":
				return !valuesEqual(leftValue, rightValue), nil
			default:
				return compare(leftValue, rightValue, op), nil
			}
		}}
	case "+", "-":
		op := binary.op
		return compiledExpr{source: binary, fn: func(state *renderState, ctx *context) (any, error) {
			leftValue, err := eval(left, state, ctx)
			if err != nil {
				return nil, err
			}
			rightValue, err := eval(right, state, ctx)
			if err != nil {
				return nil, err
			}
			return arithmetic(op, leftValue, rightValue), nil
		}}
	}
	return compiledExpr{source: binary, fn: func(state *renderState, ctx *context) (any, error) {
		leftValue, err := eval(left, state, ctx)
		if err != nil {
			return nil, err
		}
		rightValue, err := eval(right, state, ctx)
		if err != nil {
			return nil, err
		}
		return evalBinaryWithValues(binary.op, leftValue, rightValue), nil
	}}
}

func evalBinaryWithValues(op string, left, right any) any {
	switch op {
	case "in":
		return containsValue(right, left)
	case "not in":
		return !containsValue(right, left)
	case "is":
		return valuesEqual(left, right)
	case "is not":
		return !valuesEqual(left, right)
	case "==":
		return valuesEqual(left, right)
	case "!=", "<>":
		return !valuesEqual(left, right)
	case "<", "<=", ">", ">=":
		return compare(left, right, op)
	case "+", "-":
		return arithmetic(op, left, right)
	}
	return nil
}

func compileFiltered(filtered filteredExpr) compiledExpr {
	value := compileExpr(filtered.value)
	filters := append([]filterCall(nil), filtered.filters...)
	for i := range filters {
		args := make([]expr, len(filters[i].args))
		for j, arg := range filters[i].args {
			args[j] = compileExpr(arg)
		}
		filters[i].args = args
	}
	return compiledExpr{source: filtered, fn: func(state *renderState, ctx *context) (any, error) {
		result, err := eval(value, state, ctx)
		if err != nil {
			return nil, err
		}
		for _, call := range filters {
			result, err = applyFilter(result, call, state, ctx)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	}}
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
		case c >= '0' && c <= '9' || c == '-' && i+1 < len(input) && input[i+1] >= '0' && input[i+1] <= '9' && !endsValue(tokens):
			start := i
			if c == '-' {
				i++
			}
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
				if strings.ContainsRune("()<>|=,:+-", rune(c)) {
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

// endsValue reports whether the last token completes an operand, in which case
// a following "-" is a subtraction rather than a sign.
func endsValue(tokens []argToken) bool {
	if len(tokens) == 0 {
		return false
	}
	last := tokens[len(tokens)-1]
	return last.kind == argIdent && !isOperatorWord(last.text) ||
		last.kind == argNumber || last.kind == argString || last.text == ")"
}

func isOperatorWord(word string) bool {
	switch strings.ToLower(word) {
	case "and", "or", "not", "in", "is":
		return true
	}
	return false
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

func (p *exprParser) punct(text string) bool {
	tok := p.current()
	if tok.kind != argPunct || tok.text != text {
		return false
	}
	p.advance()
	return true
}

// primary parses an operand with its filters, so that conditions such as
// "items|length > 2" work.
func (p *exprParser) primary() (expr, error) {
	value, err := p.operand()
	if err != nil {
		return nil, err
	}
	var filters []filterCall
	for p.punct("|") {
		name := p.advance()
		if name.kind != argIdent {
			return nil, fmt.Errorf("templates: expected a filter name after |")
		}
		call := filterCall{name: name.text, lower: strings.ToLower(name.text)}
		if p.punct(":") {
			arg, err := p.operand()
			if err != nil {
				return nil, err
			}
			call.args = append(call.args, arg)
		}
		filters = append(filters, call)
	}
	if len(filters) == 0 {
		return value, nil
	}
	return filteredExpr{value: value, filters: filters}, nil
}

func (p *exprParser) operand() (expr, error) {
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
		if tok.text == "_" && p.punct("(") {
			text := p.advance()
			if text.kind != argString || !p.punct(")") {
				return nil, fmt.Errorf("templates: _() needs a string literal")
			}
			return filteredExpr{value: literalExpr{value: text.value}, filters: []filterCall{{name: "trans", lower: "trans"}}}, nil
		}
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
	case compiledExpr:
		return typed.fn(state, ctx)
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
		value = deref(value)
		related, handled, err := relationSegment(state, value, segment)
		if err != nil {
			return nil, err
		}
		if handled {
			value = related
			continue
		}
		value = access(value, segment)
	}
	value, err := relationResult(state, value)
	if err != nil {
		return nil, err
	}
	return deref(value), nil
}

// deref reads through pointers to plain values and times, which nullable model
// fields use, so that templates see the value and not its address. A nil pointer
// is no value. Pointers to other structs keep their methods.
func deref(value any) any {
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Pointer {
		return value
	}
	if rv.IsNil() {
		return nil
	}
	element := rv.Elem()
	if element.Kind() == reflect.Struct && element.Type() != reflect.TypeOf(time.Time{}) {
		return value
	}
	if _, ok := value.(fmt.Stringer); ok {
		if _, byValue := element.Interface().(fmt.Stringer); !byValue {
			return value
		}
	}
	return deref(element.Interface())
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
			plan := accessPlanFor(rv.Type(), segment)
			if plan.hasMethod {
				return markSafe(value, plan.goName, callCachedMethod(rv, plan.methodIndex))
			}
			if rv.Elem().Kind() == reflect.Struct && !accessPlanFor(rv.Elem().Type(), segment).found() {
				return attribute(rv, segment)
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
		return mapView(rv, segment)
	case reflect.Slice, reflect.Array:
		if index, err := strconv.Atoi(segment); err == nil && index >= 0 && index < rv.Len() {
			return rv.Index(index).Interface()
		}
		return nil
	case reflect.Struct:
		plan := accessPlanFor(rv.Type(), segment)
		if plan.hasField {
			if field, ok := fieldByIndexSafe(rv, plan.fieldIndex); ok && field.CanInterface() {
				return markSafe(value, plan.goName, civilValue(plan, field.Interface()))
			}
			return nil
		}
		if plan.hasMethod {
			return markSafe(value, plan.goName, callCachedMethod(rv, plan.methodIndex))
		}
		return attribute(rv, segment)
	}
	return nil
}

type accessCacheKey struct {
	typ  reflect.Type
	name string
}

func (p *accessPlan) found() bool { return p.hasField || p.hasMethod }

type accessPlan struct {
	// goName is the name of the field or method that was found.
	goName string

	fieldIndex  []int
	hasField    bool
	methodIndex int
	hasMethod   bool
	// civil marks time.Time model fields holding only a date or a time.
	civil civilKind
}

type civilKind int

const (
	civilNone civilKind = iota
	civilDate
	civilTime
)

// civilKindOf reads the model field type from the foundry struct tag.
func civilKindOf(tag reflect.StructTag) civilKind {
	kind, _, _ := strings.Cut(tag.Get("foundry"), ",")
	switch strings.TrimSpace(kind) {
	case "DateField":
		return civilDate
	case "TimeField":
		return civilTime
	}
	return civilNone
}

// civilValue marks the value of a DateField or TimeField so that it is shown
// as a date or a time and never moved to another time zone.
func civilValue(plan *accessPlan, value any) any {
	if plan.civil == civilNone {
		return value
	}
	stamp, ok := value.(time.Time)
	if pointer, isPointer := value.(*time.Time); isPointer {
		if pointer == nil {
			return nil
		}
		stamp, ok = *pointer, true
	}
	switch {
	case !ok:
		return value
	case plan.civil == civilDate:
		return timezone.DateOnly(stamp)
	}
	return timezone.TimeOnly(stamp)
}

var accessPlans sync.Map // accessCacheKey -> *accessPlan

// looseAccess resolves Django spellings such as "has_next" or "title" to the
// exported Go member (HasNext, Title), ignoring case and underscores.
func looseAccess(t reflect.Type, name string, plan *accessPlan) {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return
	}
	wanted := strings.ReplaceAll(name, "_", "")
	structType := t
	if structType.Kind() == reflect.Pointer {
		structType = structType.Elem()
	}
	if structType.Kind() == reflect.Struct {
		for _, field := range reflect.VisibleFields(structType) {
			if field.IsExported() && !field.Anonymous && strings.EqualFold(field.Name, wanted) {
				// Through a pointer, leave the field to the dereferenced value.
				if t.Kind() == reflect.Struct {
					plan.hasField, plan.goName = true, field.Name
					plan.fieldIndex = append([]int(nil), field.Index...)
				}
				return
			}
		}
	}
	for i := 0; i < t.NumMethod(); i++ {
		if method := t.Method(i); method.Type.NumIn() == 1 && strings.EqualFold(method.Name, wanted) {
			plan.hasMethod = true
			plan.methodIndex, plan.goName = i, method.Name
			return
		}
	}
}

func accessPlanFor(t reflect.Type, name string) *accessPlan {
	key := accessCacheKey{typ: t, name: name}
	if cached, ok := accessPlans.Load(key); ok {
		return cached.(*accessPlan)
	}
	plan := &accessPlan{}
	if t.Kind() == reflect.Struct {
		if field, found := t.FieldByName(name); found && field.PkgPath == "" {
			plan.hasField, plan.goName = true, field.Name
			plan.fieldIndex = append([]int(nil), field.Index...)
		}
	}
	if !plan.hasField {
		for i := 0; i < t.NumMethod(); i++ {
			method := t.Method(i)
			if method.Name != name {
				continue
			}
			// Type methods include the receiver in NumIn; callMethod requires a
			// zero-argument method.
			if method.Type.NumIn() == 1 {
				plan.hasMethod = true
				plan.methodIndex, plan.goName = i, method.Name
			}
			break
		}
	}
	if !plan.hasField && !plan.hasMethod {
		looseAccess(t, name, plan)
	}
	if plan.hasField && t.Kind() == reflect.Struct {
		plan.civil = civilKindOf(t.FieldByIndex(plan.fieldIndex).Tag)
	}
	actual, _ := accessPlans.LoadOrStore(key, plan)
	return actual.(*accessPlan)
}

func fieldByIndexSafe(value reflect.Value, index []int) (reflect.Value, bool) {
	for _, fieldIndex := range index {
		for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
			if value.IsNil() {
				return reflect.Value{}, false
			}
			value = value.Elem()
		}
		if value.Kind() != reflect.Struct || fieldIndex >= value.NumField() {
			return reflect.Value{}, false
		}
		value = value.Field(fieldIndex)
	}
	return value, true
}

func callCachedMethod(value reflect.Value, index int) any {
	if index < 0 || index >= value.NumMethod() {
		return nil
	}
	return callMethodValue(value.Method(index))
}

func callMethodValue(method reflect.Value) (result any) {
	if method.Type().NumIn() != 0 {
		return nil
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			if runtimeErr, ok := recovered.(runtime.Error); ok && strings.Contains(runtimeErr.Error(), "nil pointer") {
				result = nil
				return
			}
			panic(recovered)
		}
	}()
	results := method.Call(nil)
	if len(results) == 0 {
		return nil
	}
	if len(results) == 2 && !results[1].IsNil() {
		return nil
	}
	return results[0].Interface()
}

func callMethod(method reflect.Value) any {
	return callMethodValue(method)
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
	if l, ok := timeValue(left); ok {
		if r, ok := timeValue(right); ok {
			return l.Equal(r)
		}
	}
	return reflect.DeepEqual(left, right)
}

func timeValue(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case zonedTime:
		return typed.Time, true
	}
	return time.Time{}, false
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
	if l, ok := timeValue(left); ok {
		if r, ok := timeValue(right); ok {
			switch op {
			case "<":
				return l.Before(r)
			case "<=":
				return !l.After(r)
			case ">":
				return l.After(r)
			case ">=":
				return !l.Before(r)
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

func sourceExpr(expression expr) expr {
	for {
		compiled, ok := expression.(compiledExpr)
		if !ok {
			return expression
		}
		expression = compiled.source
	}
}
