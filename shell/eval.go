package shell

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

var errorType = reflect.TypeOf((*error)(nil)).Elem()

func (s *Shell) evaluate(line string) (value any, printed bool, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			value = nil
			printed = false
			err = fmt.Errorf("%v", recovered)
		}
	}()

	if expression, parseErr := parser.ParseExpr(line); parseErr == nil {
		result, evalErr := s.evalExpr(expression)
		return result, true, evalErr
	}

	source := "package shell\nfunc _() {\n" + line + "\n}"
	file, parseErr := parser.ParseFile(token.NewFileSet(), "shell", source, 0)
	if parseErr != nil {
		return nil, false, parseErr
	}
	declaration, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok {
		return nil, false, fmt.Errorf("shell: could not parse input")
	}
	for _, statement := range declaration.Body.List {
		switch typed := statement.(type) {
		case *ast.AssignStmt:
			results := make([]any, len(typed.Rhs))
			for i, expression := range typed.Rhs {
				result, evalErr := s.evalExpr(expression)
				if evalErr != nil {
					return nil, false, evalErr
				}
				results[i] = result
			}
			if len(typed.Rhs) == 1 {
				if multiple, ok := results[0].(multiValue); ok && len(typed.Lhs) > 1 {
					results = append([]any(nil), multiple...)
				}
			}
			for _, result := range results {
				if _, ok := result.(multiValue); ok && len(typed.Lhs) > 1 {
					return nil, false, fmt.Errorf("shell: a multi-value call cannot be combined with other values")
				}
			}
			if len(typed.Lhs) != len(results) {
				return nil, false, fmt.Errorf("shell: assignment needs the same number of targets and values")
			}
			for i, target := range typed.Lhs {
				identifier, ok := target.(*ast.Ident)
				if !ok {
					return nil, false, fmt.Errorf("shell: assignment target must be a variable")
				}
				if identifier.Name == "_" {
					continue
				}
				if typed.Tok == token.DEFINE {
					s.symbols[identifier.Name] = results[i]
					continue
				}
				if _, exists := s.symbols[identifier.Name]; !exists {
					return nil, false, fmt.Errorf("shell: %s is not defined", identifier.Name)
				}
				s.symbols[identifier.Name] = results[i]
			}
			if len(results) == 0 {
				value, printed = nil, false
			} else {
				value, printed = results[len(results)-1], false
			}
		case *ast.ExprStmt:
			result, evalErr := s.evalExpr(typed.X)
			if evalErr != nil {
				return nil, false, evalErr
			}
			value, printed = result, true
		case *ast.IncDecStmt:
			identifier, ok := typed.X.(*ast.Ident)
			if !ok {
				return nil, false, fmt.Errorf("shell: ++/-- needs a variable")
			}
			current, exists := s.symbols[identifier.Name]
			if !exists {
				return nil, false, fmt.Errorf("shell: %s is not defined", identifier.Name)
			}
			number, ok := asInt(current)
			if !ok {
				return nil, false, fmt.Errorf("shell: %s is not an integer", identifier.Name)
			}
			if typed.Tok == token.INC {
				number++
			} else {
				number--
			}
			s.symbols[identifier.Name] = number
			value, printed = number, false
		default:
			return nil, false, fmt.Errorf("shell: unsupported statement %T", statement)
		}
	}
	return value, printed, nil
}

type multiValue []any

func (s *Shell) evalExpr(expression ast.Expr) (any, error) {
	s.steps++
	if s.maxSteps > 0 && s.steps > s.maxSteps {
		return nil, fmt.Errorf("shell: evaluation limit exceeded (%d steps)", s.maxSteps)
	}
	s.depth++
	defer func() { s.depth-- }()
	if s.depth > 512 {
		return nil, fmt.Errorf("shell: expression nesting limit exceeded")
	}
	switch typed := expression.(type) {
	case *ast.BasicLit:
		switch typed.Kind {
		case token.INT:
			value, err := strconv.ParseInt(typed.Value, 0, 64)
			if err != nil {
				return nil, err
			}
			return value, nil
		case token.FLOAT:
			return strconv.ParseFloat(typed.Value, 64)
		case token.STRING:
			return strconv.Unquote(typed.Value)
		case token.CHAR:
			return strconv.Unquote(typed.Value)
		}
		return nil, fmt.Errorf("shell: unsupported literal %s", typed.Value)
	case *ast.Ident:
		if value, ok := s.symbols[typed.Name]; ok {
			return value, nil
		}
		switch typed.Name {
		case "nil":
			return nil, nil
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, fmt.Errorf("shell: undefined: %s", typed.Name)
	case *ast.ParenExpr:
		return s.evalExpr(typed.X)
	case *ast.UnaryExpr:
		return s.evalUnary(typed)
	case *ast.BinaryExpr:
		return s.evalBinary(typed)
	case *ast.SelectorExpr:
		receiver, err := s.evalExpr(typed.X)
		if err != nil {
			return nil, err
		}
		return accessMember(receiver, typed.Sel.Name)
	case *ast.CallExpr:
		return s.evalCall(typed)
	case *ast.IndexExpr:
		container, err := s.evalExpr(typed.X)
		if err != nil {
			return nil, err
		}
		index, err := s.evalExpr(typed.Index)
		if err != nil {
			return nil, err
		}
		return indexValue(container, index)
	case *ast.CompositeLit:
		return s.evalComposite(typed)
	case *ast.StarExpr:
		return s.evalExpr(typed.X)
	}
	return nil, fmt.Errorf("shell: unsupported expression %T", expression)
}

func (s *Shell) evalUnary(expression *ast.UnaryExpr) (any, error) {
	value, err := s.evalExpr(expression.X)
	if err != nil {
		return nil, err
	}
	switch expression.Op {
	case token.NOT:
		return !truthy(value), nil
	case token.SUB:
		if number, ok := asFloat(value); ok {
			if integer, ok := asInt(value); ok {
				return -integer, nil
			}
			return -number, nil
		}
		return nil, fmt.Errorf("shell: cannot negate %T", value)
	case token.ADD:
		return value, nil
	}
	return nil, fmt.Errorf("shell: unsupported operator %s", expression.Op)
}

func (s *Shell) evalBinary(expression *ast.BinaryExpr) (any, error) {
	left, err := s.evalExpr(expression.X)
	if err != nil {
		return nil, err
	}
	switch expression.Op {
	case token.LAND:
		if !truthy(left) {
			return false, nil
		}
		right, err := s.evalExpr(expression.Y)
		if err != nil {
			return nil, err
		}
		return truthy(right), nil
	case token.LOR:
		if truthy(left) {
			return true, nil
		}
		right, err := s.evalExpr(expression.Y)
		if err != nil {
			return nil, err
		}
		return truthy(right), nil
	}
	right, err := s.evalExpr(expression.Y)
	if err != nil {
		return nil, err
	}

	switch expression.Op {
	case token.ADD:
		if l, ok := left.(string); ok {
			if r, ok := right.(string); ok {
				return l + r, nil
			}
		}
		return arithmetic(expression.Op, left, right)
	case token.SUB, token.MUL, token.QUO, token.REM:
		return arithmetic(expression.Op, left, right)
	case token.EQL:
		return valuesEqual(left, right), nil
	case token.NEQ:
		return !valuesEqual(left, right), nil
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		return compareValues(expression.Op, left, right), nil
	}
	return nil, fmt.Errorf("shell: unsupported operator %s", expression.Op)
}

func (s *Shell) evalCall(call *ast.CallExpr) (any, error) {
	args := make([]any, 0, len(call.Args))
	for _, argument := range call.Args {
		value, err := s.evalExpr(argument)
		if err != nil {
			return nil, err
		}
		args = append(args, value)
	}

	if identifier, ok := call.Fun.(*ast.Ident); ok {
		if converted, handled, err := convertBuiltin(identifier.Name, args); handled {
			return converted, err
		}
		if value, exists := s.symbols[identifier.Name]; exists {
			if function, ok := value.(func(...any) (any, error)); ok {
				return function(args...)
			}
		}
		return nil, fmt.Errorf("shell: undefined function %s", identifier.Name)
	}

	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, fmt.Errorf("shell: unsupported call")
	}
	receiver, err := s.evalExpr(selector.X)
	if err != nil {
		return nil, err
	}
	methodValue := reflect.ValueOf(receiver)
	if !methodValue.IsValid() {
		return nil, fmt.Errorf("shell: cannot call %s on nil", selector.Sel.Name)
	}
	method := methodValue.MethodByName(selector.Sel.Name)
	if !method.IsValid() {
		member, memberErr := accessMember(receiver, selector.Sel.Name)
		if memberErr == nil {
			if reflected := reflect.ValueOf(member); reflected.IsValid() && reflected.Kind() == reflect.Func {
				method = reflected
			}
		}
	}
	if !method.IsValid() {
		return nil, fmt.Errorf("shell: %T has no method %s", receiver, selector.Sel.Name)
	}
	inputs, err := prepareCallArgs(method.Type(), args)
	if err != nil {
		return nil, err
	}
	results := method.Call(inputs)
	return unwrapResults(results)
}

func prepareCallArgs(function reflect.Type, args []any) ([]reflect.Value, error) {
	inputs := make([]reflect.Value, 0, len(args))
	fixed := function.NumIn()
	variadic := function.IsVariadic()
	for i, argument := range args {
		var target reflect.Type
		switch {
		case variadic && i >= fixed-1:
			target = function.In(fixed - 1).Elem()
		case i < fixed:
			target = function.In(i)
		default:
			return nil, fmt.Errorf("shell: too many arguments")
		}
		value, err := convertArg(argument, target)
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, value)
	}
	minimum := fixed
	if variadic {
		minimum = fixed - 1
	}
	if len(args) < minimum {
		return nil, fmt.Errorf("shell: too few arguments")
	}
	return inputs, nil
}

func convertArg(value any, target reflect.Type) (reflect.Value, error) {
	if value == nil {
		switch target.Kind() {
		case reflect.Interface, reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func:
			return reflect.Zero(target), nil
		}
		return reflect.Value{}, fmt.Errorf("shell: nil is not assignable to %s", target)
	}
	current := reflect.ValueOf(value)
	if current.Type().AssignableTo(target) {
		return current, nil
	}
	if current.Type().ConvertibleTo(target) {
		if target.Kind() == reflect.String {
			return reflect.ValueOf(fmt.Sprint(value)).Convert(target), nil
		}
		return current.Convert(target), nil
	}
	return reflect.Value{}, fmt.Errorf("shell: cannot use %T as %s", value, target)
}

func unwrapResults(results []reflect.Value) (any, error) {
	switch len(results) {
	case 0:
		return nil, nil
	case 1:
		return results[0].Interface(), nil
	}
	if results[len(results)-1].Type().Implements(errorType) {
		last := results[len(results)-1]
		switch last.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			if last.IsNil() {
				return results[0].Interface(), nil
			}
		}
		return nil, last.Interface().(error)
	}
	out := make(multiValue, len(results))
	for i, result := range results {
		out[i] = result.Interface()
	}
	return out, nil
}

func convertBuiltin(name string, args []any) (any, bool, error) {
	if name == "len" {
		if len(args) != 1 {
			return nil, true, fmt.Errorf("len needs one argument")
		}
		return lengthOf(args[0])
	}
	if len(args) != 1 {
		return nil, false, nil
	}
	switch name {
	case "int", "int64":
		switch typed := args[0].(type) {
		case int64:
			return typed, true, nil
		case float64:
			return int64(typed), true, nil
		case string:
			value, err := strconv.ParseInt(typed, 10, 64)
			return value, true, err
		}
	case "float64":
		number, ok := asFloat(args[0])
		if !ok {
			return nil, true, fmt.Errorf("cannot convert %T to float64", args[0])
		}
		return number, true, nil
	case "string":
		return fmt.Sprint(args[0]), true, nil
	case "bool":
		return truthy(args[0]), true, nil
	}
	return nil, false, nil
}

func (s *Shell) evalComposite(literal *ast.CompositeLit) (any, error) {
	switch literal.Type.(type) {
	case *ast.ArrayType:
		values := make([]any, 0, len(literal.Elts))
		for _, element := range literal.Elts {
			value, err := s.evalExpr(element)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	case *ast.MapType:
		values := make(map[string]any, len(literal.Elts))
		for _, element := range literal.Elts {
			pair, ok := element.(*ast.KeyValueExpr)
			if !ok {
				return nil, fmt.Errorf("shell: map literal needs key: value pairs")
			}
			key, err := s.evalExpr(pair.Key)
			if err != nil {
				return nil, err
			}
			value, err := s.evalExpr(pair.Value)
			if err != nil {
				return nil, err
			}
			values[fmt.Sprint(key)] = value
		}
		return values, nil
	}
	return nil, fmt.Errorf("shell: unsupported composite literal")
}

func accessMember(receiver any, name string) (any, error) {
	if receiver == nil {
		return nil, fmt.Errorf("shell: nil has no member %s", name)
	}
	value := reflect.ValueOf(receiver)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil, fmt.Errorf("shell: nil has no member %s", name)
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Struct:
		field := value.FieldByName(name)
		if field.IsValid() && field.CanInterface() {
			return field.Interface(), nil
		}
	case reflect.Map:
		keyType := value.Type().Key()
		if !reflect.TypeOf(name).ConvertibleTo(keyType) {
			return nil, fmt.Errorf("shell: map key type %s cannot use %q", keyType, name)
		}
		key := reflect.ValueOf(name).Convert(keyType)
		entry := value.MapIndex(key)
		if entry.IsValid() {
			return entry.Interface(), nil
		}
		return nil, nil
	}
	return nil, fmt.Errorf("shell: no member %s", name)
}

func indexValue(container, index any) (any, error) {
	if container == nil {
		return nil, fmt.Errorf("shell: cannot index nil")
	}
	value := reflect.ValueOf(container)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil, fmt.Errorf("shell: cannot index nil")
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Slice, reflect.Array:
		position, ok := asInt(index)
		if !ok {
			return nil, fmt.Errorf("shell: index must be an integer")
		}
		if position < 0 || int(position) >= value.Len() {
			return nil, fmt.Errorf("shell: index %d out of range", position)
		}
		return value.Index(int(position)).Interface(), nil
	case reflect.Map:
		key, err := convertArg(index, value.Type().Key())
		if err != nil {
			return nil, err
		}
		entry := value.MapIndex(key)
		if !entry.IsValid() {
			return nil, nil
		}
		return entry.Interface(), nil
	}
	return nil, fmt.Errorf("shell: cannot index %T", container)
}

func lengthOf(value any) (any, bool, error) {
	if value == nil {
		return int64(0), true, nil
	}
	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer {
		if reflected.IsNil() {
			return int64(0), true, nil
		}
		reflected = reflected.Elem()
	}
	switch reflected.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return int64(reflected.Len()), true, nil
	}
	return nil, true, fmt.Errorf("len of %T", value)
}

func arithmetic(operator token.Token, left, right any) (any, error) {
	li, leftInt := asInt(left)
	ri, rightInt := asInt(right)
	if leftInt && rightInt {
		switch operator {
		case token.SUB:
			return li - ri, nil
		case token.MUL:
			return li * ri, nil
		case token.QUO:
			if ri == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return li / ri, nil
		case token.REM:
			if ri == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return li % ri, nil
		}
	}
	lf, okLeft := asFloat(left)
	rf, okRight := asFloat(right)
	if !okLeft || !okRight {
		return nil, fmt.Errorf("shell: invalid operands for %s", operator)
	}
	switch operator {
	case token.ADD:
		return lf + rf, nil
	case token.SUB:
		return lf - rf, nil
	case token.MUL:
		return lf * rf, nil
	case token.QUO:
		if rf == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		return lf / rf, nil
	}
	return nil, fmt.Errorf("shell: invalid operator %s", operator)
}

func asInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	}
	return 0, false
}

func asFloat(value any) (float64, bool) {
	if integer, ok := asInt(value); ok {
		return float64(integer), true
	}
	switch typed := value.(type) {
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	}
	return 0, false
}

func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	}
	if number, ok := asFloat(value); ok {
		return number != 0
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return reflected.Len() > 0
	}
	return true
}

func valuesEqual(left, right any) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if l, ok := asFloat(left); ok {
		if r, ok := asFloat(right); ok {
			return l == r
		}
	}
	if l, ok := left.(string); ok {
		if r, ok := right.(string); ok {
			return l == r
		}
	}
	return reflect.DeepEqual(left, right)
}

func compareValues(operator token.Token, left, right any) bool {
	if l, ok := asFloat(left); ok {
		if r, ok := asFloat(right); ok {
			switch operator {
			case token.LSS:
				return l < r
			case token.LEQ:
				return l <= r
			case token.GTR:
				return l > r
			case token.GEQ:
				return l >= r
			}
		}
	}
	if l, ok := left.(string); ok {
		if r, ok := right.(string); ok {
			switch operator {
			case token.LSS:
				return l < r
			case token.LEQ:
				return l <= r
			case token.GTR:
				return l > r
			case token.GEQ:
				return l >= r
			}
		}
	}
	return false
}

func formatValue(value any) string {
	if value == nil {
		return "nil"
	}
	if text, ok := value.(string); ok {
		return strconv.Quote(text)
	}
	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Interface {
		reflected = reflected.Elem()
	}
	if reflected.Kind() == reflect.Pointer {
		if reflected.IsNil() {
			return "nil"
		}
		element := reflected.Elem()
		if element.Kind() == reflect.Struct {
			return fmt.Sprintf("%+v", element.Interface())
		}
		return formatValue(element.Interface())
	}
	if multiple, ok := value.(multiValue); ok {
		parts := make([]string, len(multiple))
		for i, item := range multiple {
			parts[i] = formatValue(item)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	switch reflected.Kind() {
	case reflect.Slice, reflect.Array:
		parts := make([]string, reflected.Len())
		for i := 0; i < reflected.Len(); i++ {
			parts[i] = formatValue(reflected.Index(i).Interface())
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case reflect.Map:
		type entry struct {
			key   string
			value string
		}
		entries := make([]entry, 0, reflected.Len())
		for _, key := range reflected.MapKeys() {
			entries = append(entries, entry{
				key:   fmt.Sprint(key.Interface()),
				value: formatValue(reflected.MapIndex(key).Interface()),
			})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
		parts := make([]string, len(entries))
		for i, item := range entries {
			parts[i] = item.key + ": " + item.value
		}
		return "map{" + strings.Join(parts, ", ") + "}"
	case reflect.Struct:
		return fmt.Sprintf("%+v", value)
	}
	return fmt.Sprint(value)
}
