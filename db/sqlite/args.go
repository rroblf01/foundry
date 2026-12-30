package sqlite

import "reflect"

// plainArgs replaces values of defined types, such as time.Duration or an
// enumeration, with their underlying basic value.
func plainArgs(args []any) []any {
	out := args
	for i, arg := range args {
		value := reflect.ValueOf(arg)
		if !value.IsValid() || value.Type().PkgPath() == "" {
			continue
		}
		var plain any
		switch value.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			plain = value.Int()
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			plain = value.Uint()
		case reflect.String:
			plain = value.String()
		case reflect.Bool:
			plain = value.Bool()
		case reflect.Float32, reflect.Float64:
			plain = value.Float()
		default:
			continue
		}
		if &out[0] == &args[0] {
			out = append([]any(nil), args...)
		}
		out[i] = plain
	}
	return out
}
