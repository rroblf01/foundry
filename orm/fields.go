package orm

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rroblf01/foundry/v3/errs"
)

// Field type names accepted in foundry struct tags.
const (
	AutoField                 = "AutoField"
	BigAutoField              = "BigAutoField"
	CharField                 = "CharField"
	TextField                 = "TextField"
	SlugField                 = "SlugField"
	EmailField                = "EmailField"
	URLField                  = "URLField"
	IntegerField              = "IntegerField"
	BigIntegerField           = "BigIntegerField"
	SmallIntegerField         = "SmallIntegerField"
	PositiveIntegerField      = "PositiveIntegerField"
	PositiveBigIntegerField   = "PositiveBigIntegerField"
	PositiveSmallIntegerField = "PositiveSmallIntegerField"
	DecimalField              = "DecimalField"
	FloatField                = "FloatField"
	BooleanField              = "BooleanField"
	DateField                 = "DateField"
	DateTimeField             = "DateTimeField"
	TimeField                 = "TimeField"
	DurationField             = "DurationField"
	GenericIPAddressField     = "GenericIPAddressField"
	IPAddressField            = "IPAddressField"
	UUIDField                 = "UUIDField"
	JSONField                 = "JSONField"
	VectorField               = "VectorField"
	BinaryField               = "BinaryField"
	ArrayField                = "ArrayField"
	HStoreField               = "HStoreField"
	RangeField                = "RangeField"
	GeometryField             = "GeometryField"
	PointField                = "PointField"
	RasterField               = "RasterField"
	FileField                 = "FileField"
	ImageField                = "ImageField"
	FilePathField             = "FilePathField"
	ForeignKey                = "ForeignKey"
	OneToOne                  = "OneToOne"
	ManyToMany                = "ManyToMany"
)

// Choice is one value/label pair for a field with choices.
type Choice struct {
	Value string
	Label string
}

// fieldOptions is the parsed content of a foundry struct tag.
type fieldOptions struct {
	generated      string
	typ            string
	choices        []Choice
	verboseName    string
	helpText       string
	editable       bool
	editableSet    bool
	uniqueForDate  string
	uniqueForMonth string
	uniqueForYear  string
	maxLength      int
	maxDigits      int
	decimalPlaces  int
	null           bool
	blank          bool
	unique         bool
	primaryKey     bool
	autoNowAdd     bool
	autoNow        bool
	hasDefault     bool
	defaultValue   string
	defaultNow     bool
	column         string
	indexDB        bool
	onDelete       string
	relatedName    string
	through        string
	uploadTo       string
	baseType       string
	rangeType      string
	srid           int
	extensions     []string
	maxSize        int64
	minWidth       int
	minHeight      int
	maxWidth       int
	maxHeight      int
}

// balanced reports whether every parenthesis and quote of expression closes.
func balanced(expression string) bool {
	depth, quote := 0, byte(0)
	for i := 0; i < len(expression); i++ {
		switch c := expression[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
	}
	return depth == 0 && quote == 0
}

func parseTag(tag string) (fieldOptions, error) {
	opts := fieldOptions{editable: true, srid: 4326}
	parts := strings.Split(tag, ",")
	opts.typ = strings.TrimSpace(parts[0])
	if opts.typ == "" {
		return opts, errs.ImproperlyConfigured("empty field type in tag %q", tag)
	}
	options := parts[1:]
	// on_delete only makes sense on a relation, so the type may be omitted as
	// in `foundry:"on_delete=CASCADE,related_name=posts"`.
	if strings.HasPrefix(opts.typ, "on_delete=") {
		opts.typ, options = ForeignKey, parts
	}
	for index := 0; index < len(options); index++ {
		part := strings.TrimSpace(options[index])
		// The expression of a generated column may hold commas inside its
		// parentheses or quotes.
		if strings.HasPrefix(part, "generated=") {
			for !balanced(part) && index+1 < len(options) {
				index++
				part += "," + options[index]
			}
		}
		if part == "" {
			continue
		}
		key, value, hasValue := strings.Cut(part, "=")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "generated":
			if !hasValue || value == "" || !balanced(value) {
				return opts, errs.ImproperlyConfigured("generated needs an SQL expression")
			}
			opts.generated = value
		case "max_length":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return opts, errs.ImproperlyConfigured("invalid max_length %q", value)
			}
			opts.maxLength = n
		case "max_digits":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return opts, errs.ImproperlyConfigured("invalid max_digits %q", value)
			}
			opts.maxDigits = n
		case "decimal_places":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return opts, errs.ImproperlyConfigured("invalid decimal_places %q", value)
			}
			opts.decimalPlaces = n
		case "null":
			opts.null = true
		case "blank":
			opts.blank = true
		case "unique":
			opts.unique = true
		case "primary_key":
			opts.primaryKey = true
		case "auto_now_add":
			opts.autoNowAdd = true
		case "auto_now":
			opts.autoNow = true
		case "default":
			if !hasValue {
				return opts, errs.ImproperlyConfigured("default needs a value")
			}
			opts.hasDefault = true
			opts.defaultValue = value
			if value == "now" {
				opts.defaultNow = true
			}
		case "choices":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("choices needs a value")
			}
			for _, item := range strings.Split(value, "|") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				choiceValue, label, hasLabel := strings.Cut(item, ":")
				choiceValue = strings.TrimSpace(choiceValue)
				label = strings.TrimSpace(label)
				if !hasLabel || label == "" {
					label = choiceValue
				}
				if choiceValue == "" {
					return opts, errs.ImproperlyConfigured("choices contains an empty value")
				}
				opts.choices = append(opts.choices, Choice{Value: choiceValue, Label: label})
			}
		case "verbose_name":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("verbose_name needs a value")
			}
			opts.verboseName = value
		case "help_text":
			if !hasValue {
				return opts, errs.ImproperlyConfigured("help_text needs a value")
			}
			opts.helpText = value
		case "editable":
			opts.editableSet = true
			if !hasValue {
				return opts, errs.ImproperlyConfigured("editable needs true or false")
			}
			opts.editable = strings.EqualFold(value, "true") || value == "1"
		case "db_index":
			if !hasValue {
				return opts, errs.ImproperlyConfigured("db_index needs true or false")
			}
			opts.indexDB = strings.EqualFold(value, "true") || value == "1"
		case "db_default":
			if !hasValue {
				return opts, errs.ImproperlyConfigured("db_default needs a value")
			}
			opts.hasDefault = true
			opts.defaultValue = value
			if value == "now" {
				opts.defaultNow = true
			}
		case "unique_for_date":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("unique_for_date needs a field name")
			}
			opts.uniqueForDate = value
		case "unique_for_month":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("unique_for_month needs a field name")
			}
			opts.uniqueForMonth = value
		case "unique_for_year":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("unique_for_year needs a field name")
			}
			opts.uniqueForYear = value
		case "column", "db_column":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("%s needs a value", key)
			}
			opts.column = value
		case "index":
			opts.indexDB = true
		case "on_delete":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("on_delete needs a value")
			}
			opts.onDelete = value
		case "related_name":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("related_name needs a value")
			}
			opts.relatedName = value
		case "through":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("through needs a model name")
			}
			opts.through = value
		case "base_type":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("base_type needs a type")
			}
			opts.baseType = value
		case "range_type":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("range_type needs a type")
			}
			opts.rangeType = value
		case "srid":
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 0 {
				return opts, errs.ImproperlyConfigured("invalid srid %q", value)
			}
			opts.srid = parsed
		case "upload_to":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("upload_to needs a value")
			}
			opts.uploadTo = value
		case "extensions":
			if !hasValue || value == "" {
				return opts, errs.ImproperlyConfigured("extensions needs a value")
			}
			for _, extension := range strings.Split(value, "|") {
				extension = strings.TrimSpace(extension)
				if extension == "" {
					continue
				}
				if !strings.HasPrefix(extension, ".") {
					extension = "." + extension
				}
				opts.extensions = append(opts.extensions, strings.ToLower(extension))
			}
		case "max_size":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 1 {
				return opts, errs.ImproperlyConfigured("invalid max_size %q", value)
			}
			opts.maxSize = n
		case "min_width", "min_height", "max_width", "max_height":
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return opts, errs.ImproperlyConfigured("invalid %s %q", key, value)
			}
			switch key {
			case "min_width":
				opts.minWidth = n
			case "min_height":
				opts.minHeight = n
			case "max_width":
				opts.maxWidth = n
			case "max_height":
				opts.maxHeight = n
			}
		default:
			return opts, errs.ImproperlyConfigured("unknown tag option %q", key)
		}
	}
	return opts, nil
}

// sqlTypeFor maps a field type and its options to a PostgreSQL column type.
func sqlTypeFor(opts fieldOptions) (string, error) {
	maxLen := func(def int) int {
		if opts.maxLength > 0 {
			return opts.maxLength
		}
		return def
	}
	switch opts.typ {
	case AutoField:
		return "serial", nil
	case BigAutoField:
		return "bigserial", nil
	case CharField:
		if opts.maxLength < 1 {
			return "", errs.ImproperlyConfigured("CharField requires max_length")
		}
		return fmt.Sprintf("varchar(%d)", opts.maxLength), nil
	case SlugField:
		return fmt.Sprintf("varchar(%d)", maxLen(50)), nil
	case EmailField:
		return fmt.Sprintf("varchar(%d)", maxLen(254)), nil
	case URLField:
		return fmt.Sprintf("varchar(%d)", maxLen(200)), nil
	case TextField:
		return "text", nil
	case IntegerField, PositiveIntegerField:
		return "integer", nil
	case BigIntegerField, PositiveBigIntegerField:
		return "bigint", nil
	case SmallIntegerField, PositiveSmallIntegerField:
		return "smallint", nil
	case DecimalField:
		if opts.maxDigits < 1 {
			return "", errs.ImproperlyConfigured("DecimalField requires max_digits")
		}
		if opts.decimalPlaces > opts.maxDigits {
			return "", errs.ImproperlyConfigured("DecimalField decimal_places cannot exceed max_digits")
		}
		return fmt.Sprintf("numeric(%d,%d)", opts.maxDigits, opts.decimalPlaces), nil
	case FloatField:
		return "double precision", nil
	case BooleanField:
		return "boolean", nil
	case DateField:
		return "date", nil
	case DateTimeField:
		return "timestamp with time zone", nil
	case TimeField:
		return "time", nil
	case DurationField:
		return "bigint", nil
	case GenericIPAddressField:
		return "varchar(39)", nil
	case IPAddressField:
		return "varchar(15)", nil
	case UUIDField:
		return "uuid", nil
	case JSONField:
		return "jsonb", nil
	case VectorField:
		return "vector", nil
	case BinaryField:
		return "bytea", nil
	case ArrayField:
		base := strings.TrimSpace(opts.baseType)
		if base == "" {
			base = "text"
		}
		return base + "[]", nil
	case HStoreField:
		return "hstore", nil
	case RangeField:
		kind := strings.TrimSpace(opts.rangeType)
		if kind == "" {
			kind = "int4range"
		}
		return kind, nil
	case GeometryField:
		if opts.srid > 0 {
			return fmt.Sprintf("geometry(Geometry,%d)", opts.srid), nil
		}
		return "geometry", nil
	case PointField:
		if opts.srid > 0 {
			return fmt.Sprintf("geometry(Point,%d)", opts.srid), nil
		}
		return "geometry(Point)", nil
	case RasterField:
		return "raster", nil
	case FileField, ImageField:
		return fmt.Sprintf("varchar(%d)", maxLen(100)), nil
	case FilePathField:
		return fmt.Sprintf("varchar(%d)", maxLen(255)), nil
	case ForeignKey, OneToOne:
		return "bigint", nil
	default:
		return "", errs.ImproperlyConfigured("unsupported field type %q", opts.typ)
	}
}

// validateGoType checks that a Go field can hold the declared field type.
func validateGoType(opts fieldOptions, t reflect.Type) error {
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	switch opts.typ {
	case ForeignKey, OneToOne, ManyToMany:
		return nil
	case CharField, TextField, SlugField, EmailField, URLField, UUIDField, FileField, ImageField,
		FilePathField, GenericIPAddressField, IPAddressField:
		if base.Kind() != reflect.String {
			return fmt.Errorf("%s needs a string field, got %s", opts.typ, t)
		}
	case IntegerField, BigIntegerField, SmallIntegerField,
		PositiveIntegerField, PositiveBigIntegerField, PositiveSmallIntegerField:
		switch base.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			return fmt.Errorf("%s needs an integer field, got %s", opts.typ, t)
		}
	case DecimalField:
		switch base.Kind() {
		case reflect.String, reflect.Float32, reflect.Float64:
		default:
			return fmt.Errorf("DecimalField needs a string or float field, got %s", t)
		}
	case FloatField:
		if base.Kind() != reflect.Float32 && base.Kind() != reflect.Float64 {
			return fmt.Errorf("FloatField needs a float field, got %s", t)
		}
	case BooleanField:
		if base.Kind() != reflect.Bool {
			return fmt.Errorf("BooleanField needs a bool field, got %s", t)
		}
	case DateField, DateTimeField, TimeField:
		if base != reflect.TypeOf(time.Time{}) {
			return fmt.Errorf("%s needs a time.Time field, got %s", opts.typ, t)
		}
	case DurationField:
		if base != reflect.TypeOf(time.Duration(0)) {
			return fmt.Errorf("DurationField needs a time.Duration field, got %s", t)
		}
	case ArrayField:
		if base.Kind() != reflect.Slice && base.Kind() != reflect.Array {
			return fmt.Errorf("ArrayField needs a slice or array, got %s", t)
		}
	case HStoreField:
		if base.Kind() != reflect.Map {
			return fmt.Errorf("HStoreField needs a map, got %s", t)
		}
	case RangeField:
		if base.Kind() != reflect.Struct {
			return fmt.Errorf("RangeField needs a struct, got %s", t)
		}
	case GeometryField, PointField:
		if base.Kind() != reflect.Struct {
			return fmt.Errorf("%s needs a Geometry struct, got %s", opts.typ, t)
		}
	case RasterField:
		if base.Kind() != reflect.Struct {
			return fmt.Errorf("%s needs a Raster struct, got %s", opts.typ, t)
		}
	case VectorField:
		if base.Kind() != reflect.Slice || (base.Elem().Kind() != reflect.Float32 && base.Elem().Kind() != reflect.Float64) {
			return fmt.Errorf("VectorField needs a float slice, got %s", t)
		}
	case BinaryField:
		if base.Kind() != reflect.Slice || base.Elem().Kind() != reflect.Uint8 {
			return fmt.Errorf("BinaryField needs a []byte field, got %s", t)
		}
	case JSONField:
		switch base.Kind() {
		case reflect.Func, reflect.Chan, reflect.UnsafePointer:
			return fmt.Errorf("JSONField cannot store %s", t)
		}
	}
	return nil
}

// defaultValue converts the textual default into a value of the field type.
func defaultValue(opts fieldOptions, t reflect.Type) (any, error) {
	if !opts.hasDefault || opts.defaultNow {
		return nil, nil
	}
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	raw := opts.defaultValue
	switch opts.typ {
	case BooleanField:
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, errs.ImproperlyConfigured("invalid boolean default %q", raw)
		}
		return reflect.ValueOf(v).Convert(base).Interface(), nil
	case IntegerField, BigIntegerField, SmallIntegerField,
		PositiveIntegerField, PositiveBigIntegerField, PositiveSmallIntegerField:
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, errs.ImproperlyConfigured("invalid integer default %q", raw)
		}
		return reflect.ValueOf(v).Convert(base).Interface(), nil
	case FloatField, DecimalField:
		if opts.typ == DecimalField && base.Kind() == reflect.String {
			return raw, nil
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, errs.ImproperlyConfigured("invalid float default %q", raw)
		}
		return reflect.ValueOf(v).Convert(base).Interface(), nil
	case DateField, DateTimeField, TimeField:
		layout := "2006-01-02 15:04:05"
		if opts.typ == DateField {
			layout = "2006-01-02"
		}
		v, err := time.Parse(layout, raw)
		if err != nil {
			return nil, errs.ImproperlyConfigured("invalid time default %q", raw)
		}
		return v, nil
	case BinaryField:
		return []byte(raw), nil
	default:
		return reflect.ValueOf(raw).Convert(base).Interface(), nil
	}
}

// snakeCase converts Go exported names to column identifiers.
func snakeCase(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := runes[i-1]
				var next rune
				if i+1 < len(runes) {
					next = runes[i+1]
				}
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && unicode.IsLower(next)) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
