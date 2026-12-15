package db

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var timeType = reflect.TypeOf(time.Time{})

// Assign copies database values into the destinations. It is the shared
// implementation behind Rows.Scan.
func Assign(dest []any, values []any) error {
	if len(dest) != len(values) {
		return fmt.Errorf("foundry: scan expects %d destinations, got %d", len(values), len(dest))
	}
	for i := range dest {
		if err := AssignOne(dest[i], values[i]); err != nil {
			return fmt.Errorf("foundry: column %d: %w", i, err)
		}
	}
	return nil
}

// AssignOne copies a single database value into dest, which must be a non-nil
// pointer. NULL values are stored as the zero value of the destination.
func AssignOne(dest any, src any) error {
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("destination must be a non-nil pointer, got %T", dest)
	}
	return setValue(rv.Elem(), src)
}

func setValue(dst reflect.Value, src any) error {
	if !dst.CanSet() {
		return fmt.Errorf("destination %s is not settable", dst.Type())
	}
	if src == nil {
		dst.SetZero()
		return nil
	}

	// time.Time is a struct with unexported fields, so it needs explicit
	// handling before the generic struct path.
	if dst.Kind() != reflect.Pointer && dst.CanAddr() {
		if scanner, ok := dst.Addr().Interface().(interface{ SetDatabaseValue(any) error }); ok {
			return scanner.SetDatabaseValue(src)
		}
	}

	if dst.Type() == timeType {
		switch v := src.(type) {
		case time.Time:
			dst.Set(reflect.ValueOf(v))
			return nil
		case string:
			t, err := ParseTime(v)
			if err != nil {
				return err
			}
			dst.Set(reflect.ValueOf(t))
			return nil
		case []byte:
			t, err := ParseTime(string(v))
			if err != nil {
				return err
			}
			dst.Set(reflect.ValueOf(t))
			return nil
		}
	}

	if dst.Kind() == reflect.Pointer {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return setValue(dst.Elem(), src)
	}

	if dst.Kind() == reflect.Interface {
		if dst.NumMethod() == 0 {
			dst.Set(reflect.ValueOf(src))
			return nil
		}
		sv := reflect.ValueOf(src)
		if sv.Type().AssignableTo(dst.Type()) {
			dst.Set(sv)
			return nil
		}
		return fmt.Errorf("cannot assign %T to %s", src, dst.Type())
	}

	sv := reflect.ValueOf(src)

	switch dst.Kind() {
	case reflect.String:
		dst.SetString(toString(src))
		return nil
	case reflect.Bool:
		v, err := toBool(src)
		if err != nil {
			return err
		}
		dst.SetBool(v)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v, err := toInt64(src)
		if err != nil {
			return err
		}
		if dst.OverflowInt(v) {
			return fmt.Errorf("%d overflows %s", v, dst.Type())
		}
		dst.SetInt(v)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v, err := toUint64(src)
		if err != nil {
			return err
		}
		if dst.OverflowUint(v) {
			return fmt.Errorf("%d overflows %s", v, dst.Type())
		}
		dst.SetUint(v)
		return nil
	case reflect.Float32, reflect.Float64:
		v, err := toFloat64(src)
		if err != nil {
			return err
		}
		if dst.OverflowFloat(v) {
			return fmt.Errorf("%v overflows %s", v, dst.Type())
		}
		dst.SetFloat(v)
		return nil
	case reflect.Slice:
		if dst.Type().Elem().Kind() == reflect.Uint8 {
			switch v := src.(type) {
			case []byte:
				dst.SetBytes(append([]byte(nil), v...))
				return nil
			case string:
				dst.SetBytes([]byte(v))
				return nil
			}
		}
	}

	if dst.Kind() == reflect.Slice && dst.Type().Elem().Kind() != reflect.Uint8 && sv.Kind() == reflect.Slice {
		out := reflect.MakeSlice(dst.Type(), sv.Len(), sv.Len())
		for i := 0; i < sv.Len(); i++ {
			if err := setValue(out.Index(i), sv.Index(i).Interface()); err != nil {
				return err
			}
		}
		dst.Set(out)
		return nil
	}
	if sv.Type().AssignableTo(dst.Type()) {
		dst.Set(sv)
		return nil
	}
	if sv.Type().ConvertibleTo(dst.Type()) {
		dst.Set(sv.Convert(dst.Type()))
		return nil
	}
	return fmt.Errorf("cannot assign %T to %s", src, dst.Type())
}

func toString(src any) string {
	switch v := src.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(src)
	}
}

func toBool(src any) (bool, error) {
	switch v := src.(type) {
	case bool:
		return v, nil
	case string:
		switch v {
		case "t", "true", "TRUE", "1", "yes", "on":
			return true, nil
		case "f", "false", "FALSE", "0", "no", "off":
			return false, nil
		}
	case []byte:
		return toBool(string(v))
	case int64:
		return v != 0, nil
	case int, int8, int16, int32:
		v64, err := toInt64(v)
		if err != nil {
			return false, err
		}
		return v64 != 0, nil
	case uint, uint8, uint16, uint32, uint64:
		v64, err := toUint64(v)
		if err != nil {
			return false, err
		}
		return v64 != 0, nil
	}
	return false, fmt.Errorf("cannot convert %T to bool", src)
}

func toInt64(src any) (int64, error) {
	switch v := src.(type) {
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case int8:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case uint64:
		if v > math.MaxInt64 {
			return 0, fmt.Errorf("%d overflows int64", v)
		}
		return int64(v), nil
	case uint:
		if uint64(v) > math.MaxInt64 {
			return 0, fmt.Errorf("%d overflows int64", v)
		}
		return int64(v), nil
	case uint8:
		return int64(v), nil
	case uint16:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < -9223372036854775808.0 || v >= 9223372036854775808.0 {
			return 0, fmt.Errorf("%v overflows int64", v)
		}
		if v != math.Trunc(v) {
			return 0, fmt.Errorf("%v is not an integer", v)
		}
		return int64(v), nil
	case float32:
		return toInt64(float64(v))
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	case []byte:
		return toInt64(string(v))
	}
	return 0, fmt.Errorf("cannot convert %T to integer", src)
}

func toUint64(src any) (uint64, error) {
	switch v := src.(type) {
	case uint64:
		return v, nil
	case uint:
		return uint64(v), nil
	case uint8:
		return uint64(v), nil
	case uint16:
		return uint64(v), nil
	case uint32:
		return uint64(v), nil
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("%d is negative", v)
		}
		return uint64(v), nil
	case int:
		return toUint64(int64(v))
	case int8:
		return toUint64(int64(v))
	case int16:
		return toUint64(int64(v))
	case int32:
		return toUint64(int64(v))
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("%v is not a valid unsigned integer", v)
		}
		if v < 0 {
			return 0, fmt.Errorf("%v is negative", v)
		}
		if v != math.Trunc(v) {
			return 0, fmt.Errorf("%v is not an integer", v)
		}
		if v >= 18446744073709551616.0 {
			return 0, fmt.Errorf("%v overflows uint64", v)
		}
		return uint64(v), nil
	case float32:
		return toUint64(float64(v))
	case string:
		return strconv.ParseUint(v, 10, 64)
	case []byte:
		return toUint64(string(v))
	}
	return 0, fmt.Errorf("cannot convert %T to unsigned integer", src)
}

func toFloat64(src any) (float64, error) {
	switch v := src.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int8:
		return float64(v), nil
	case int16:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case uint:
		return float64(v), nil
	case uint8:
		return float64(v), nil
	case uint16:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case string:
		return strconv.ParseFloat(v, 64)
	case []byte:
		return toFloat64(string(v))
	}
	return 0, fmt.Errorf("cannot convert %T to float", src)
}

// ParseTime parses the timestamp formats returned by PostgreSQL and SQLite.
var (
	parsedTimeCache     sync.Map // string -> time.Time
	parsedTimeCacheSize atomic.Int64
)

const maxParsedTimeCache = 4096

var timeLayouts = []string{
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999Z07",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04:05.999999999",
	time.RFC3339Nano,
	"2006-01-02",
	"15:04:05.999999999",
	"15:04:05",
	"15:04",
}

func ParseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if cached, ok := parsedTimeCache.Load(s); ok {
		return cached.(time.Time), nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			if parsedTimeCacheSize.Add(1) <= maxParsedTimeCache {
				parsedTimeCache.Store(s, t)
			} else {
				parsedTimeCacheSize.Add(-1)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q", s)
}
