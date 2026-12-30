// Package validators provides Django's built-in value validators. Every
// validator is a func(any) error, so it can be used both in forms
// (forms.Validators) and in models (Meta.Validators). Nil and empty values are
// accepted: requiring a value is the job of Required, not of a validator.
package validators

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Validator checks one value.
type Validator = func(value any) error

// Error is a validation failure. Message is the translatable format string and
// Args its parameters.
type Error struct {
	Code    string
	Message string
	Args    []any
}

// Error implements error.
func (e *Error) Error() string {
	if len(e.Args) == 0 {
		return e.Message
	}
	return fmt.Sprintf(e.Message, e.Args...)
}

func fail(code, message string, args ...any) error {
	return &Error{Code: code, Message: message, Args: args}
}

// value dereferences pointers and reports whether there is something to check.
func value(input any) (reflect.Value, bool) {
	rv := reflect.ValueOf(input)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return rv, false
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || (rv.Kind() == reflect.String && rv.Len() == 0) {
		return rv, false
	}
	return rv, true
}

func textValidator(check func(string) error) Validator {
	return func(input any) error {
		rv, ok := value(input)
		if !ok {
			return nil
		}
		if rv.Kind() == reflect.String {
			return check(rv.String())
		}
		return check(fmt.Sprint(rv.Interface()))
	}
}

// Regex requires the value to match the pattern somewhere, like
// RegexValidator; anchor the pattern to match the whole value. It panics on an
// invalid pattern, as patterns are program constants.
func Regex(pattern, message string) Validator {
	compiled := regexp.MustCompile(pattern)
	if message == "" {
		message = "Enter a valid value."
	}
	return textValidator(func(text string) error {
		if !compiled.MatchString(text) {
			return fail("invalid", message)
		}
		return nil
	})
}

var (
	emailLocalPattern = regexp.MustCompile("^[-!#$%&'*+/=?^_`{}|~0-9A-Za-z]+(\\.[-!#$%&'*+/=?^_`{}|~0-9A-Za-z]+)*$")
	labelPattern      = regexp.MustCompile(`^[\p{L}\p{N}]([\p{L}\p{N}-]{0,61}[\p{L}\p{N}])?$`)
	slugPattern       = regexp.MustCompile(`^[-a-zA-Z0-9_]+$`)
	unicodeSlug       = regexp.MustCompile(`^[-\p{L}\p{M}\p{N}_]+$`)
	uuidPattern       = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)
	commaIntegers     = regexp.MustCompile(`^-?\d+(,-?\d+)*$`)
)

func validHost(host string) bool {
	if host == "localhost" || net.ParseIP(host) != nil {
		return true
	}
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	if len(labels) < 2 || len(host) > 253 {
		return false
	}
	for _, label := range labels {
		if !labelPattern.MatchString(label) {
			return false
		}
	}
	last := labels[len(labels)-1]
	_, err := strconv.Atoi(last)
	return utf8.RuneCountInString(last) >= 2 && err != nil
}

// Email validates an e-mail address.
var Email = textValidator(func(text string) error {
	at := strings.LastIndexByte(text, '@')
	if at < 1 || len(text) > 320 || !emailLocalPattern.MatchString(text[:at]) || !validHost(text[at+1:]) {
		return fail("invalid", "Enter a valid email address.")
	}
	return nil
})

// URL validates an http, https, ftp or ftps URL.
var URL = URLWithSchemes("http", "https", "ftp", "ftps")

// URLWithSchemes validates a URL restricted to the given schemes.
func URLWithSchemes(schemes ...string) Validator {
	return textValidator(func(text string) error {
		parsed, err := url.Parse(text)
		if err == nil && !strings.ContainsAny(text, " \t\r\n") && len(text) <= 2048 && validHost(parsed.Hostname()) {
			for _, scheme := range schemes {
				if strings.EqualFold(parsed.Scheme, scheme) {
					return nil
				}
			}
		}
		return fail("invalid", "Enter a valid URL.")
	})
}

// Slug accepts letters, numbers, underscores and hyphens.
var Slug = Regex(slugPattern.String(), "Enter a valid “slug” consisting of letters, numbers, underscores or hyphens.")

// UnicodeSlug is Slug with non-ASCII letters allowed.
var UnicodeSlug = Regex(unicodeSlug.String(), "Enter a valid “slug” consisting of Unicode letters, numbers, underscores, or hyphens.")

// UUID validates a UUID, with or without hyphens.
var UUID = Regex(uuidPattern.String(), "Enter a valid UUID.")

// Integer validates a whole number.
var Integer = textValidator(func(text string) error {
	if _, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err != nil {
		return fail("invalid", "Enter a valid integer.")
	}
	return nil
})

// CommaSeparatedIntegerList validates digits separated by commas.
var CommaSeparatedIntegerList = Regex(commaIntegers.String(), "Enter only digits separated by commas.")

// IPv4 validates an IPv4 address.
var IPv4 = textValidator(func(text string) error {
	if ip := net.ParseIP(text); ip == nil || strings.Contains(text, ":") {
		return fail("invalid", "Enter a valid IPv4 address.")
	}
	return nil
})

// IPv6 validates an IPv6 address.
var IPv6 = textValidator(func(text string) error {
	if ip := net.ParseIP(text); ip == nil || !strings.Contains(text, ":") {
		return fail("invalid", "Enter a valid IPv6 address.")
	}
	return nil
})

// ProhibitNullCharacters rejects NUL bytes.
var ProhibitNullCharacters = textValidator(func(text string) error {
	if strings.ContainsRune(text, 0) {
		return fail("null_characters_not_allowed", "Null characters are not allowed.")
	}
	return nil
})

func numeric(input any) (float64, bool) {
	rv, ok := value(input)
	if !ok {
		return 0, false
	}
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	case reflect.String:
		parsed, err := strconv.ParseFloat(rv.String(), 64)
		return parsed, err == nil
	}
	return 0, false
}

// MinValue requires a number greater than or equal to limit.
func MinValue(limit float64) Validator {
	return func(input any) error {
		if n, ok := numeric(input); ok && n < limit {
			return fail("min_value", "Ensure this value is greater than or equal to %v.", limit)
		}
		return nil
	}
}

// MaxValue requires a number less than or equal to limit.
func MaxValue(limit float64) Validator {
	return func(input any) error {
		if n, ok := numeric(input); ok && n > limit {
			return fail("max_value", "Ensure this value is less than or equal to %v.", limit)
		}
		return nil
	}
}

// StepValue requires a multiple of step.
func StepValue(step float64) Validator {
	return func(input any) error {
		n, ok := numeric(input)
		if ok && step != 0 {
			ratio := n / step
			if math.Abs(ratio-math.Round(ratio)) > 1e-9 {
				return fail("step_size", "Ensure this value is a multiple of step size %v.", step)
			}
		}
		return nil
	}
}

func length(input any) (int, bool) {
	rv, ok := value(input)
	if !ok {
		return 0, false
	}
	switch rv.Kind() {
	case reflect.String:
		return utf8.RuneCountInString(rv.String()), true
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len(), rv.Len() > 0
	}
	return 0, false
}

// MinLength requires at least limit characters (or items).
func MinLength(limit int) Validator {
	return func(input any) error {
		if n, ok := length(input); ok && n < limit {
			return fail("min_length", "Ensure this value has at least %d characters.", limit)
		}
		return nil
	}
}

// MaxLength requires at most limit characters (or items).
func MaxLength(limit int) Validator {
	return func(input any) error {
		if n, ok := length(input); ok && n > limit {
			return fail("max_length", "Ensure this value has at most %d characters.", limit)
		}
		return nil
	}
}

// Decimal limits the total digits and decimal places of a number, like
// DecimalValidator.
func Decimal(maxDigits, decimalPlaces int) Validator {
	return func(input any) error {
		rv, ok := value(input)
		if !ok {
			return nil
		}
		var text string
		switch rv.Kind() {
		case reflect.String:
			text = strings.TrimSpace(rv.String())
		case reflect.Float32, reflect.Float64:
			text = strconv.FormatFloat(rv.Float(), 'f', -1, 64)
		default:
			text = fmt.Sprint(rv.Interface())
		}
		text = strings.TrimLeft(text, "+-")
		whole, fraction, _ := strings.Cut(text, ".")
		whole = strings.TrimLeft(whole, "0")
		if strings.Trim(whole+fraction, "0123456789") != "" {
			return fail("invalid", "Enter a number.")
		}
		switch {
		case len(whole)+len(fraction) > maxDigits:
			return fail("max_digits", "Ensure that there are no more than %d digits in total.", maxDigits)
		case len(fraction) > decimalPlaces:
			return fail("max_decimal_places", "Ensure that there are no more than %d decimal places.", decimalPlaces)
		case len(whole) > maxDigits-decimalPlaces:
			return fail("max_whole_digits", "Ensure that there are no more than %d digits before the decimal point.", maxDigits-decimalPlaces)
		}
		return nil
	}
}

// FileExtension restricts the extension of a file name. It accepts strings and
// values with a Name() method or a Filename field.
func FileExtension(allowed ...string) Validator {
	return func(input any) error {
		name := fileName(input)
		if name == "" {
			return nil
		}
		extension := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		for _, candidate := range allowed {
			if strings.ToLower(strings.TrimPrefix(candidate, ".")) == extension {
				return nil
			}
		}
		return fail("invalid_extension", "File extension “%s” is not allowed. Allowed extensions are: %s.", extension, strings.Join(allowed, ", "))
	}
}

func fileName(input any) string {
	if named, ok := input.(interface{ Name() string }); ok {
		return named.Name()
	}
	rv, ok := value(input)
	if !ok {
		return ""
	}
	if rv.Kind() == reflect.String {
		return rv.String()
	}
	if rv.Kind() == reflect.Struct {
		if field := rv.FieldByName("Filename"); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}
