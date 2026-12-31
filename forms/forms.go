// Package forms implements declarative forms, validation and HTML rendering,
// the counterpart of django.forms.
package forms

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/orm"
)

// Translate localizes validation messages. It defaults to i18n.Gettext and
// can be replaced by applications that need a different catalog or bundle.
var Translate = func(ctx context.Context, msgid string) string {
	return i18n.Gettext(ctx, msgid)
}

func translate(ctx context.Context, msgid string) string {
	if Translate == nil {
		return msgid
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return Translate(ctx, msgid)
}

// Field types.
const (
	TypeChar          = "char"
	TypeText          = "text"
	TypeEmail         = "email"
	TypePassword      = "password"
	TypeInteger       = "integer"
	TypeFloat         = "float"
	TypeBoolean       = "boolean"
	TypeDate          = "date"
	TypeDateTime      = "datetime"
	TypeTime          = "time"
	TypeDuration      = "duration"
	TypeIP            = "ip"
	TypeChoice        = "choice"
	TypeFile          = "file"
	TypeImage         = "image"
	TypeModelChoice   = "model_choice"
	TypeModelMultiple = "model_multiple"
)

// Choice is one option of a select field.
type Choice struct {
	Value string
	Label string
}

// Field describes one form field.
type Field struct {
	Name     string
	Label    string
	Help     string
	Type     string
	Required bool
	// Disabled fields ignore submitted values, use Initial and render a
	// disabled widget. Required validation is bypassed.
	Disabled  bool
	MaxLength int
	MinLength int
	Choices   []Choice
	// EmptyLabel adds a leading blank option to a ChoiceField. Model choice
	// fields always have one and use EmptyLabel to override its "---------".
	EmptyLabel string
	Initial    any
	Accept     string

	// Model binds this field to a registered model for ModelChoiceField and
	// ModelMultipleChoiceField.
	Model *orm.Ops

	// LabelFunc renders model choices. By default it uses String() when present,
	// then Meta.NaturalKey, then common name fields.
	LabelFunc func(any) string

	// SplitDateTime renders a DateTime field as separate date and time inputs
	// named Name_date and Name_time.
	SplitDateTime bool

	// Widget overrides the default HTML input. It receives the rendering
	// context, submitted or initial values and the HTML name/id.
	Widget func(ctx context.Context, values []string, name, id string) string

	// Attrs adds HTML attributes such as class, style or placeholder.
	Attrs map[string]string

	// Media lists CSS and JavaScript assets required by the widget.
	Media Media

	// Validators run after the field has been cleaned.
	Validators []Validator

	// UploadTo overrides ModelForm.UploadTo for this field.
	UploadTo string
	// AllowedExtensions limits file names, e.g. []string{".png", ".jpg"}.
	AllowedExtensions []string
	// MaxFileSize limits uploads in bytes. Zero is unlimited.
	MaxFileSize int64
	// Image dimension bounds. Zero disables the corresponding check.
	MinWidth  int
	MinHeight int
	MaxWidth  int
	MaxHeight int
	// Input overrides the kind of widget: InputHidden, InputTextarea,
	// InputPassword, InputRadio or InputCheckbox.
	Input string
	// MaxDigits and DecimalPlaces limit Decimal fields.
	MaxDigits     int
	DecimalPlaces int
	// ErrorMessages replaces messages by code; see the ErrorMessages option.
	ErrorMessages map[string]string

	multi *multiSpec
}

// Media lists stylesheet and script URLs used by widgets.
type Media struct {
	CSS []string
	JS  []string
}

// Empty reports whether the media has no assets.
func (m Media) Empty() bool { return len(m.CSS) == 0 && len(m.JS) == 0 }

// Render returns link and script tags for the media assets.
func (m Media) Render() string {
	var builder strings.Builder
	for _, href := range m.CSS {
		fmt.Fprintf(&builder, `<link rel="stylesheet" href="%s">`, html.EscapeString(href))
	}
	for _, src := range m.JS {
		fmt.Fprintf(&builder, `<script src="%s"></script>`, html.EscapeString(src))
	}
	return builder.String()
}

// Validator checks a cleaned field value.
type Validator func(value any) error

// Option customises a field.
type Option func(*Field)

// Label sets the field label.
func Label(text string) Option { return func(f *Field) { f.Label = text } }

// Help sets the help text.
func Help(text string) Option { return func(f *Field) { f.Help = text } }

// Required marks the field as required.
func Required() Option { return func(f *Field) { f.Required = true } }

// Disabled marks the field as disabled: submitted values are ignored, Initial
// is used, required validation is bypassed and the widget renders disabled.
func Disabled() Option {
	return func(f *Field) {
		f.Disabled = true
		if f.Attrs == nil {
			f.Attrs = make(map[string]string)
		}
		if _, ok := f.Attrs["disabled"]; !ok {
			f.Attrs["disabled"] = "disabled"
		}
	}
}

// MaxLength sets the maximum character length.
func MaxLength(length int) Option { return func(f *Field) { f.MaxLength = length } }

// MinLength sets the minimum character length.
func MinLength(length int) Option { return func(f *Field) { f.MinLength = length } }

// Initial sets the initial value.
func Initial(value any) Option { return func(f *Field) { f.Initial = value } }

// WithMedia attaches CSS and JavaScript assets to a field.
func WithMedia(css, js []string) Option {
	return func(f *Field) {
		f.Media.CSS = append(f.Media.CSS, css...)
		f.Media.JS = append(f.Media.JS, js...)
	}
}

// Validators attaches validators that run after cleaning.
func Validators(validators ...Validator) Option {
	return func(f *Field) { f.Validators = append(f.Validators, validators...) }
}

// Attrs adds HTML attributes to the rendered widget.
func Attrs(values map[string]string) Option {
	return func(f *Field) {
		if f.Attrs == nil {
			f.Attrs = make(map[string]string)
		}
		for key, value := range values {
			f.Attrs[key] = value
		}
	}
}

// Options sets the choices of a select field.
func Options(choices ...Choice) Option {
	return func(f *Field) { f.Choices = append(f.Choices, choices...) }
}

func newField(kind, name string, opts ...Option) *Field {
	field := &Field{Name: name, Label: name, Type: kind}
	for _, option := range opts {
		option(field)
	}
	return field
}

// Char is a text input.
func Char(name string, opts ...Option) *Field {
	field := newField(TypeChar, name, opts...)
	return field
}

// Text is a textarea.
func Text(name string, opts ...Option) *Field { return newField(TypeText, name, opts...) }

// Email is an email input.
func Email(name string, opts ...Option) *Field { return newField(TypeEmail, name, opts...) }

// Password is a password input.
func Password(name string, opts ...Option) *Field {
	return newField(TypePassword, name, opts...)
}

// Integer is a whole number input.
func Integer(name string, opts ...Option) *Field { return newField(TypeInteger, name, opts...) }

// Float is a decimal input.
func Float(name string, opts ...Option) *Field { return newField(TypeFloat, name, opts...) }

// Boolean is a checkbox.
func Boolean(name string, opts ...Option) *Field { return newField(TypeBoolean, name, opts...) }

// Date is a date input.
func Date(name string, opts ...Option) *Field { return newField(TypeDate, name, opts...) }

// Duration is a duration input such as "1h30m".
func Duration(name string, opts ...Option) *Field { return newField(TypeDuration, name, opts...) }

// IP is an IPv4/IPv6 address input.
func IP(name string, opts ...Option) *Field { return newField(TypeIP, name, opts...) }

// DateTime is a datetime-local input.
func DateTime(name string, opts ...Option) *Field {
	return newField(TypeDateTime, name, opts...)
}

// Time is a time input such as "14:30" or "14:30:05".
func Time(name string, opts ...Option) *Field {
	return newField(TypeTime, name, opts...)
}

// SplitDateTime is a DateTime field rendered as separate date and time
// inputs named Name_date and Name_time.
func SplitDateTime(name string, opts ...Option) *Field {
	field := newField(TypeDateTime, name, opts...)
	field.SplitDateTime = true
	return field
}

// ChoiceLabel sets a custom label renderer for model choices.
func ChoiceLabel(fn func(any) string) Option {
	return func(f *Field) { f.LabelFunc = fn }
}

// EmptyLabel sets the label of the blank option of a select.
func EmptyLabel(label string) Option {
	return func(f *Field) { f.EmptyLabel = label }
}

// blankOption renders the empty choice of a single select, unless the choices
// already provide one.
func blankOption(label string, choices []Choice) string {
	for _, choice := range choices {
		if choice.Value == "" {
			return ""
		}
	}
	if label == "" {
		label = "---------"
	}
	return `<option value="">` + html.EscapeString(label) + `</option>`
}

// ModelChoiceField is a select populated from a registered model.
func ModelChoiceField(name string, model *orm.Ops, opts ...Option) *Field {
	field := newField(TypeModelChoice, name, opts...)
	field.Model = model
	return field
}

// ModelMultipleChoiceField is a multi-select populated from a registered model.
func ModelMultipleChoiceField(name string, model *orm.Ops, opts ...Option) *Field {
	field := newField(TypeModelMultiple, name, opts...)
	field.Model = model
	return field
}

// File is a file upload input.
func File(name string, opts ...Option) *Field { return newField(TypeFile, name, opts...) }

// Image is an image upload input.
func Image(name string, opts ...Option) *Field {
	return newField(TypeImage, name, opts...)
}

// ChoiceField is a select.
func ChoiceField(name string, opts ...Option) *Field {
	return newField(TypeChoice, name, opts...)
}

func (f *Field) clean(raw []string, uploads ...*files.UploadedFile) (any, string) {
	return f.cleanWithContext(context.Background(), raw, uploads...)
}

func (f *Field) cleanWithContext(ctx context.Context, raw []string, uploads ...*files.UploadedFile) (any, string) {
	if f.Disabled {
		return f.cleanDisabled(ctx)
	}
	value := ""
	if len(raw) > 0 {
		value = raw[0]
	}
	trimmed := strings.TrimSpace(value)

	switch f.Type {
	case TypeModelChoice, TypeModelMultiple:
		return f.cleanModelChoice(ctx, raw)
	case TypeFile, TypeImage:
		var uploaded *files.UploadedFile
		if len(uploads) > 0 {
			uploaded = uploads[0]
		}
		if uploaded == nil || uploaded.Size == 0 {
			if f.Initial != nil && fmt.Sprint(f.Initial) != "" {
				return f.Initial, ""
			}
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		file := uploaded
		if f.MaxFileSize > 0 && file.Size > f.MaxFileSize {
			return nil, f.message(ctx, "File is too large.")
		}
		if len(f.AllowedExtensions) > 0 {
			extension := strings.ToLower(filepath.Ext(file.Filename))
			allowed := false
			for _, candidate := range f.AllowedExtensions {
				if extension == strings.ToLower(candidate) {
					allowed = true
					break
				}
			}
			if !allowed {
				return nil, f.message(ctx, "File type is not allowed.")
			}
		}
		if f.Type == TypeImage {
			width, height, _, err := files.ImageDimensions(file.Bytes())
			if err != nil {
				return nil, f.message(ctx, "Upload a valid image. The file you uploaded was either not an image or a corrupted image.")
			}
			if (f.MinWidth > 0 && width < f.MinWidth) || (f.MinHeight > 0 && height < f.MinHeight) ||
				(f.MaxWidth > 0 && width > f.MaxWidth) || (f.MaxHeight > 0 && height > f.MaxHeight) {
				return nil, f.message(ctx, "Image dimensions are not allowed.")
			}
		}
		return file, ""
	case TypeChar, TypeText, TypePassword, TypeChoice:
		if f.Required && trimmed == "" {
			return nil, f.message(ctx, "This field is required.")
		}
		if f.MinLength > 0 && utf8.RuneCountInString(trimmed) < f.MinLength {
			return nil, f.message(ctx, "Ensure this value has at least %d characters.", f.MinLength)
		}
		if f.MaxLength > 0 && utf8.RuneCountInString(trimmed) > f.MaxLength {
			return nil, f.message(ctx, "Ensure this value has at most %d characters.", f.MaxLength)
		}
		if f.Type == TypeChoice && trimmed != "" {
			found := false
			for _, choice := range f.Choices {
				if choice.Value == trimmed {
					found = true
					break
				}
			}
			if !found {
				return nil, f.message(ctx, "Select a valid choice.")
			}
		}
		if f.Type == TypeChar || f.Type == TypeText {
			return trimmed, ""
		}
		return value, ""
	case TypeEmail:
		if f.Required && trimmed == "" {
			return nil, f.message(ctx, "This field is required.")
		}
		if trimmed != "" && !emailPattern(trimmed) {
			return nil, f.message(ctx, "Enter a valid email address.")
		}
		return trimmed, ""
	case TypeInteger:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		number, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return nil, f.message(ctx, "Enter a whole number.")
		}
		return number, ""
	case TypeFloat:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		number, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, f.message(ctx, "Enter a number.")
		}
		return number, ""
	case TypeBoolean:
		checked := isChecked(trimmed)
		if f.Required && !checked {
			return nil, f.message(ctx, "This field is required.")
		}
		return checked, ""
	case TypeDate:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		value, err := time.Parse("2006-01-02", trimmed)
		if err != nil {
			return nil, f.message(ctx, "Enter a valid date.")
		}
		return value, ""
	case TypeNullBoolean:
		switch strings.ToLower(trimmed) {
		case "true", "2", "on", "1", "yes":
			return true, ""
		case "false", "3", "0", "no":
			return false, ""
		}
		return nil, ""
	case TypeURL, TypeSlug, TypeUUID, TypeDecimal, TypeJSON, TypeMultipleChoice:
		return f.cleanExtra(ctx, raw, trimmed)
	case TypeDuration:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		duration, err := time.ParseDuration(trimmed)
		if err != nil {
			return nil, f.message(ctx, "Enter a valid duration.")
		}
		return duration, ""
	case TypeIP:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		if net.ParseIP(trimmed) == nil {
			return nil, f.message(ctx, "Enter a valid IP address.")
		}
		return trimmed, ""
	case TypeTime:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		if value, ok := parseTimeText(trimmed); ok {
			return value, ""
		}
		return nil, f.message(ctx, "Enter a valid time.")
	case TypeDateTime:
		if trimmed == "" {
			if f.Required {
				return nil, f.message(ctx, "This field is required.")
			}
			return nil, ""
		}
		layouts := []string{
			"2006-01-02T15:04",
			"2006-01-02T15:04:05",
			"2006-01-02 15:04:05",
			"2006-01-02 15:04",
			time.RFC3339,
		}
		for _, layout := range layouts {
			if value, err := time.Parse(layout, trimmed); err == nil {
				return value, ""
			}
		}
		return nil, f.message(ctx, "Enter a valid date and time.")
	}
	return value, ""
}

func (f *Field) cleanSplitDateTime(ctx context.Context, dateRaw, timeRaw []string) (any, string) {
	dateText := ""
	if len(dateRaw) > 0 {
		dateText = strings.TrimSpace(dateRaw[0])
	}
	timeText := ""
	if len(timeRaw) > 0 {
		timeText = strings.TrimSpace(timeRaw[0])
	}
	if dateText == "" && timeText == "" {
		if f.Required {
			return nil, f.message(ctx, "This field is required.")
		}
		return nil, ""
	}
	if dateText == "" || timeText == "" {
		return nil, f.message(ctx, "Enter a valid date and time.")
	}
	date, err := time.Parse("2006-01-02", dateText)
	if err != nil {
		return nil, f.message(ctx, "Enter a valid date and time.")
	}
	clock, ok := parseTimeText(timeText)
	if !ok {
		return nil, f.message(ctx, "Enter a valid date and time.")
	}
	return time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), clock.Second(), clock.Nanosecond(), time.UTC), ""
}

func parseTimeText(text string) (time.Time, bool) {
	for _, layout := range []string{"15:04", "15:04:05", "15:04:05.999999999"} {
		if value, err := time.Parse(layout, text); err == nil {
			return value, true
		}
	}
	return time.Time{}, false
}

func (f *Field) cleanDisabled(ctx context.Context) (any, string) {
	if f.Type == TypeMulti {
		return f.Initial, ""
	}
	if f.Initial == nil {
		switch f.Type {
		case TypeChar, TypeText, TypePassword, TypeEmail, TypeChoice, TypeIP:
			return "", ""
		case TypeBoolean:
			return false, ""
		default:
			return nil, ""
		}
	}
	if f.Type == TypeFile || f.Type == TypeImage {
		return f.Initial, ""
	}
	copy := *f
	copy.Disabled = false
	copy.Required = false
	copy.Validators = nil
	return copy.cleanWithContext(ctx, f.initialValues())
}

// derefInitial reads through the pointers that nullable model fields use, so
// that a form shows the value rather than its address. A nil pointer is no
// value. Pointers to other structs (related objects) are kept.
func derefInitial(initial any) any {
	value := reflect.ValueOf(initial)
	if value.Kind() != reflect.Pointer {
		return initial
	}
	if value.IsNil() {
		return nil
	}
	if element := value.Elem(); element.Kind() != reflect.Struct || element.Type() == reflect.TypeOf(time.Time{}) {
		return derefInitial(element.Interface())
	}
	return initial
}

func (f *Field) initialValues() []string {
	initial := derefInitial(f.Initial)
	if initial == nil {
		return nil
	}
	if f.Model != nil {
		if pkFields := modelPrimaryKeyFields(f.Model); len(pkFields) > 0 {
			if f.Type == TypeModelMultiple {
				value := reflect.ValueOf(initial)
				if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
					values := make([]string, 0, value.Len())
					for i := 0; i < value.Len(); i++ {
						values = append(values, modelChoiceValueForFields(value.Index(i).Interface(), pkFields))
					}
					return values
				}
			}
			return []string{modelChoiceValueForFields(initial, pkFields)}
		}
	}
	switch f.Type {
	case TypeNullBoolean:
		if value, ok := initial.(bool); ok {
			return []string{strconv.FormatBool(value)}
		}
	case TypeJSON:
		if text, ok := jsonText(initial); ok {
			return []string{text}
		}
	case TypeBoolean:
		value := false
		switch typed := initial.(type) {
		case bool:
			value = typed
		case string:
			value = typed == "on" || typed == "true" || typed == "1" || typed == "yes"
		}
		if value {
			return []string{"true"}
		}
		return []string{""}
	case TypeDate:
		if value, ok := initialTime(initial); ok {
			return []string{value.Format("2006-01-02")}
		}
	case TypeDateTime:
		if value, ok := initialTime(initial); ok {
			// Seconds are only spelled out when there are any, so that saving
			// an untouched form does not drop them.
			if value.Second() != 0 {
				return []string{value.Format("2006-01-02T15:04:05")}
			}
			return []string{value.Format("2006-01-02T15:04")}
		}
	case TypeTime:
		if value, ok := initialTime(initial); ok {
			return []string{value.Format("15:04:05")}
		}
	}
	value := reflect.ValueOf(initial)
	if value.Kind() == reflect.Slice || value.Kind() == reflect.Array {
		values := make([]string, 0, value.Len())
		for i := 0; i < value.Len(); i++ {
			values = append(values, fmt.Sprint(value.Index(i).Interface()))
		}
		return values
	}
	return []string{fmt.Sprint(initial)}
}

func initialTime(initial any) (time.Time, bool) {
	switch value := initial.(type) {
	case time.Time:
		return value, true
	case *time.Time:
		if value != nil {
			return *value, true
		}
	}
	return time.Time{}, false
}

func (f *Field) cleanModelChoice(ctx context.Context, raw []string) (any, string) {
	if f.Model == nil {
		return nil, f.message(ctx, "This field is not configured.")
	}
	pkFields := modelPrimaryKeyFields(f.Model)
	if len(pkFields) == 0 {
		return nil, f.message(ctx, "This field cannot use a composite primary key.")
	}
	composite := len(pkFields) > 1
	lookup := func(value string) (any, error) {
		if !composite {
			return lookupModelChoice(ctx, f.Model, pkFields[0], value)
		}
		keys, err := orm.DecodeRelationKey(value)
		if err != nil {
			return nil, err
		}
		return orm.FetchByPK(ctx, f.Model, keys...)
	}
	if f.Type == TypeModelMultiple {
		var out []any
		for _, value := range raw {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			object, err := lookup(value)
			if err != nil {
				return nil, f.message(ctx, "Select a valid choice. That choice is not one of the available choices.")
			}
			out = append(out, object)
		}
		if len(out) == 0 && f.Required {
			return nil, f.message(ctx, "This field is required.")
		}
		return out, ""
	}
	if len(raw) == 0 || strings.TrimSpace(raw[0]) == "" {
		if f.Required {
			return nil, f.message(ctx, "This field is required.")
		}
		return nil, ""
	}
	object, err := lookup(strings.TrimSpace(raw[0]))
	if err != nil {
		return nil, f.message(ctx, "Select a valid choice. That choice is not one of the available choices.")
	}
	return object, ""
}

func modelPrimaryKeyFields(ops *orm.Ops) []orm.SchemaField {
	if ops == nil {
		return nil
	}
	if len(ops.Schema.PrimaryKey) > 0 {
		out := make([]orm.SchemaField, 0, len(ops.Schema.PrimaryKey))
		for _, column := range ops.Schema.PrimaryKey {
			for _, field := range ops.Schema.Fields {
				if field.Column == column {
					out = append(out, field)
					break
				}
			}
		}
		return out
	}
	var out []orm.SchemaField
	for _, field := range ops.Schema.Fields {
		if field.PrimaryKey {
			out = append(out, field)
			break
		}
	}
	return out
}

func singlePrimaryKey(ops *orm.Ops) (orm.SchemaField, bool) {
	fields := modelPrimaryKeyFields(ops)
	if len(fields) != 1 {
		return orm.SchemaField{}, false
	}
	return fields[0], true
}

func lookupModelChoice(ctx context.Context, ops *orm.Ops, pk orm.SchemaField, raw string) (any, error) {
	value := any(raw)
	if pk.Type == "IntegerField" || pk.Type == "BigIntegerField" || pk.Type == "SmallIntegerField" ||
		pk.Type == "PositiveIntegerField" || pk.Type == "PositiveBigIntegerField" ||
		pk.Type == "PositiveSmallIntegerField" || pk.Type == "AutoField" || pk.Type == "BigAutoField" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, err
		}
		value = parsed
	}
	return ops.NewQuery().Filter(pk.Name, value).First(ctx)
}

// ModelOptions returns the selectable values for a model-backed field.
func (f *Field) ModelOptions(ctx context.Context) []Choice {
	return f.modelOptions(ctx)
}

func (f *Field) modelOptions(ctx context.Context) []Choice {
	if f.Model == nil {
		return nil
	}
	items, err := f.Model.NewQuery().All(ctx)
	if err != nil {
		return nil
	}
	pkFields := modelPrimaryKeyFields(f.Model)
	if len(pkFields) == 0 {
		return nil
	}
	options := make([]Choice, 0, len(items))
	for _, item := range items {
		value := modelChoiceValueForFields(item, pkFields)
		label := modelChoiceLabel(f.Model, item)
		if f.LabelFunc != nil {
			label = f.LabelFunc(item)
		}
		options = append(options, Choice{Value: value, Label: label})
	}
	return options
}

func modelChoiceLabel(ops *orm.Ops, item any) string {
	if stringer, ok := item.(fmt.Stringer); ok {
		if text := stringer.String(); text != "" {
			return text
		}
	}
	value := reflect.ValueOf(item)
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return fmt.Sprint(item)
	}
	names := append([]string(nil), ops.NaturalKey...)
	if len(names) == 0 {
		names = []string{"Name", "Title", "Username", "Slug", "Label", "Email"}
	}
	for _, name := range names {
		field := value.FieldByName(name)
		if field.IsValid() && field.Kind() == reflect.String && field.String() != "" {
			return field.String()
		}
	}
	for _, schemaField := range ops.Schema.Fields {
		if schemaField.PrimaryKey {
			continue
		}
		switch schemaField.Type {
		case "CharField", "TextField", "EmailField", "SlugField":
			field := value.FieldByName(schemaField.Name)
			if field.IsValid() && field.Kind() == reflect.String && field.String() != "" {
				return field.String()
			}
		}
	}
	if pkFields := modelPrimaryKeyFields(ops); len(pkFields) > 0 {
		return modelChoiceValueForFields(item, pkFields)
	}
	return ""
}

func modelChoiceValue(item any, pk orm.SchemaField) string {
	return modelChoiceValueForFields(item, []orm.SchemaField{pk})
}

func modelChoiceValueForFields(item any, pkFields []orm.SchemaField) string {
	if item == nil {
		return ""
	}
	if text, ok := item.(string); ok {
		return text
	}
	if len(pkFields) == 1 {
		value := reflectValueField(item, pkFields[0].Name)
		if !value.IsValid() {
			return fmt.Sprint(item)
		}
		return fmt.Sprint(value.Interface())
	}
	keys := make([]any, 0, len(pkFields))
	for _, field := range pkFields {
		value := reflectValueField(item, field.Name)
		if !value.IsValid() {
			return fmt.Sprint(item)
		}
		keys = append(keys, value.Interface())
	}
	encoded, err := orm.EncodeRelationKey(keys)
	if err != nil {
		return ""
	}
	return encoded
}

func reflectValueField(item any, name string) reflect.Value {
	value := reflect.ValueOf(item)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return value.FieldByName(name)
}

// isChecked reads a submitted checkbox value, ignoring case.
func isChecked(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on", "true", "1", "yes":
		return true
	}
	return false
}

var emailRegexp = regexp.MustCompile(`^[^@\s<>(),;:"\[\]\\]+@(?:[\p{L}\p{N}](?:[\p{L}\p{N}-]*[\p{L}\p{N}])?\.)+[\p{L}\p{N}-]{2,}$`)

func emailPattern(value string) bool {
	local, _, _ := strings.Cut(value, "@")
	return emailRegexp.MatchString(value) && !strings.HasPrefix(local, ".") &&
		!strings.HasSuffix(local, ".") && !strings.Contains(local, "..")
}

// Form is a bound or unbound collection of fields.
type Form struct {
	fields    []*Field
	values    url.Values
	uploaded  map[string][]*files.UploadedFile
	cleaned   map[string]any
	errors    map[string][]string
	prefix    string
	ctx       context.Context
	bound     bool
	validated bool

	cleanFields map[string][]func(any) (any, error)
	cleaners    []func(*Form) error

	// OmitRequiredAttribute stops widgets from getting the HTML required
	// attribute, like Django's use_required_attribute=False. Formsets set it so
	// that empty extra rows can be submitted.
	OmitRequiredAttribute bool
}

// CleanField registers Django's clean_<field>: fn runs after the field has been
// validated, may replace the cleaned value and rejects it by returning an error.
func (f *Form) CleanField(name string, fn func(value any) (any, error)) *Form {
	if f.cleanFields == nil {
		f.cleanFields = make(map[string][]func(any) (any, error))
	}
	f.cleanFields[name] = append(f.cleanFields[name], fn)
	f.validated = false
	return f
}

// Clean registers Django's clean(): fn runs after every field, for validation
// that involves several of them. A returned error is a non-field error; use
// AddFieldError to blame a field. Only valid fields appear in CleanedData.
//
//	form.Clean(func(f *forms.Form) error {
//		data := f.CleanedData()
//		if data["password"] != data["confirm"] {
//			return errors.New("The passwords do not match.")
//		}
//		return nil
//	})
func (f *Form) Clean(fn func(*Form) error) *Form {
	f.cleaners = append(f.cleaners, fn)
	f.validated = false
	return f
}

// New creates a form.
func New(fields ...*Field) *Form {
	return &Form{
		fields:   fields,
		values:   make(url.Values),
		uploaded: make(map[string][]*files.UploadedFile),
		cleaned:  make(map[string]any),
		errors:   make(map[string][]string),
		ctx:      context.Background(),
	}
}

// Customize applies options to a field, for example a widget or a label on a
// ModelForm. It reports whether the form has the field.
//
//	form.Customize("Born", forms.SelectDateWidget(), forms.Label("Born on"))
func (f *Form) Customize(name string, options ...Option) bool {
	field := f.field(name)
	if field == nil {
		return false
	}
	for _, option := range options {
		option(field)
	}
	f.validated = false
	return true
}

// text translates a label or help text into the language of the form's context.
func (f *Form) text(value string) string { return translateText(f.ctx, value) }

// translateText leaves empty strings alone: the empty message id of a catalog
// holds its header.
func translateText(ctx context.Context, value string) string {
	if value == "" {
		return ""
	}
	return translate(ctx, value)
}

// Fields returns the form fields.
func (f *Form) Fields() []*Field { return f.fields }

// AddField appends extra fields, for example a password confirmation on a
// ModelForm. Call it before binding the form.
func (f *Form) AddField(fields ...*Field) { f.fields = append(f.fields, fields...) }

// Bind attaches submitted values.
func (f *Form) Bind(values url.Values) *Form {
	f.values = values
	f.uploaded = make(map[string][]*files.UploadedFile)
	f.bound = true
	f.validated = false
	return f
}

// BindFiles attaches uploaded files to the form.
func (f *Form) BindFiles(uploaded map[string][]*files.UploadedFile) *Form {
	f.uploaded = uploaded
	if f.uploaded == nil {
		f.uploaded = make(map[string][]*files.UploadedFile)
	}
	f.bound = true
	f.validated = false
	return f
}

// SetPrefix sets the HTML name/id prefix used by AsDiv, as formsets do.
func (f *Form) SetPrefix(prefix string) *Form {
	f.prefix = prefix
	return f
}

// Prefix returns the HTML prefix.
func (f *Form) Prefix() string { return f.prefix }

// SetFieldWidget replaces the widget of one field. It is used by admin to
// render raw-id inputs without changing validation.
func (f *Form) SetFieldWidget(name string, widget func(ctx context.Context, values []string, name, id string) string) bool {
	field := f.field(name)
	if field == nil {
		return false
	}
	field.Widget = widget
	return true
}

// Enctype returns multipart/form-data when the form has file fields.
func (f *Form) Enctype() string {
	for _, field := range f.fields {
		if field.Type == TypeFile || field.Type == TypeImage {
			return "multipart/form-data"
		}
	}
	return "application/x-www-form-urlencoded"
}

// Files returns the uploaded files keyed by field name.
func (f *Form) Files() map[string][]*files.UploadedFile { return f.uploaded }

// BindRequest parses and binds a urlencoded or multipart request.
func (f *Form) BindRequest(r *http.Request) error {
	f.ctx = r.Context()
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return err
		}
		uploaded := make(map[string][]*files.UploadedFile)
		for name, headers := range r.MultipartForm.File {
			for _, header := range headers {
				file, err := files.FromMultipart(header)
				if err != nil {
					closeStringUploaded(uploaded)
					return err
				}
				uploaded[name] = append(uploaded[name], file)
			}
		}
		f.Bind(r.MultipartForm.Value)
		f.BindFiles(uploaded)
		return nil
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	f.Bind(r.PostForm)
	return nil
}

// BindStreamingRequest parses a multipart request with MultipartReader and
// stores file parts in temporary files instead of buffering them in memory.
// Call Close when the form is no longer needed.
func (f *Form) BindStreamingRequest(r *http.Request) error {
	if r.MultipartForm != nil {
		// A middleware (for example CSRF token extraction) already parsed the
		// multipart body; MultipartReader cannot be used after that.
		return f.BindRequest(r)
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return f.BindRequest(r)
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return err
	}
	values := make(url.Values)
	uploaded := make(map[string][]*files.UploadedFile)
	fail := func(err error) error {
		closeStringUploaded(uploaded)
		return err
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
		name := part.FormName()
		if name == "" {
			part.Close()
			continue
		}
		if part.FileName() == "" {
			data, err := io.ReadAll(io.LimitReader(part, (1<<20)+1))
			part.Close()
			if err != nil {
				return fail(err)
			}
			if len(data) > 1<<20 {
				return fail(errors.New("forms: form field exceeds the 1 MiB limit"))
			}
			values.Add(name, string(data))
			continue
		}
		file, err := files.FromPartStream(part, 64<<20)
		part.Close()
		if err != nil {
			return fail(err)
		}
		uploaded[name] = append(uploaded[name], file)
	}
	f.Bind(values)
	f.BindFiles(uploaded)
	return nil
}

func closeStringUploaded(uploaded map[string][]*files.UploadedFile) {
	for _, list := range uploaded {
		for _, file := range list {
			_ = file.Close()
		}
	}
}

// Close releases temporary files backing uploaded files.
func (f *Form) Close() error {
	var first error
	for _, list := range f.uploaded {
		for _, file := range list {
			if err := file.Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	f.uploaded = nil
	return first
}

// IsValid validates the form once and reports whether it has no errors.
func (f *Form) IsValid() bool {
	f.validate()
	return len(f.errors) == 0
}

func (f *Form) SetContext(ctx context.Context) *Form {
	if ctx == nil {
		ctx = context.Background()
	}
	f.ctx = ctx
	return f
}

func (f *Form) validate() {
	if f.validated {
		return
	}
	f.validated = true
	f.cleaned = make(map[string]any)
	f.errors = make(map[string][]string)
	for _, field := range f.fields {
		var value any
		var message string
		if field.multi != nil && !field.Disabled {
			value, message = f.cleanMulti(field)
		} else if field.SplitDateTime && !field.Disabled {
			value, message = field.cleanSplitDateTime(f.ctx, f.lookup(f.values, field.Name+"_date"), f.lookup(f.values, field.Name+"_time"))
		} else {
			uploads := f.uploaded[field.Name]
			if f.prefix != "" {
				if found, ok := f.uploaded[f.prefix+"-"+field.Name]; ok {
					uploads = found
				}
			}
			value, message = field.cleanWithContext(f.ctx, f.lookup(f.values, field.Name), uploads...)
		}
		if message == "" {
			for _, validator := range field.Validators {
				if err := validator(value); err != nil {
					message = field.validatorMessage(f.ctx, err)
					break
				}
			}
		}
		if message == "" {
			for _, clean := range f.cleanFields[field.Name] {
				cleaned, err := clean(value)
				if err != nil {
					message = field.validatorMessage(f.ctx, err)
					break
				}
				value = cleaned
			}
		}
		if message != "" {
			f.errors[field.Name] = append(f.errors[field.Name], message)
			continue
		}
		f.cleaned[field.Name] = value
	}
	for _, clean := range f.cleaners {
		if err := clean(f); err != nil {
			f.addCleanError(err)
		}
	}
}

// CleanedData returns the validated values.
func (f *Form) CleanedData() map[string]any {
	f.validate()
	return f.cleaned
}

// Errors returns the errors grouped by field. The empty key holds non-field
// errors. Unbound forms have no errors.
func (f *Form) Errors() map[string][]string {
	if f.bound {
		f.validate()
	}
	return f.errors
}

// AddError attaches a non-field error.
func (f *Form) AddError(message string) {
	f.requireValidation()
	f.errors[""] = append(f.errors[""], message)
}

// AddFieldError attaches an error to a field.
func (f *Form) AddFieldError(field, message string) {
	f.requireValidation()
	f.errors[field] = append(f.errors[field], message)
	delete(f.cleaned, field)
}

func (f *Form) requireValidation() {
	f.validate()
}

// SetInitial sets the initial value of the named fields.
func (f *Form) SetInitial(values map[string]any) {
	for name, value := range values {
		if field := f.field(name); field != nil {
			field.Initial = value
		}
	}
}

// Value returns the submitted or initial value of a field as a string.
func (f *Form) Value(name string) string {
	field := f.field(name)
	if field == nil {
		return ""
	}
	if field.Disabled {
		if values := field.initialValues(); len(values) > 0 {
			return values[0]
		}
		return ""
	}
	if f.bound {
		if values := f.lookup(f.values, name); len(values) > 0 {
			return values[0]
		}
	}
	if values := field.initialValues(); len(values) > 0 {
		return values[0]
	}
	return ""
}

// Values returns all submitted values for a field, or its initial value.
func (f *Form) Values(name string) []string {
	if field := f.field(name); field != nil && field.Disabled {
		return field.initialValues()
	}
	if field := f.field(name); field != nil && (field.multi != nil || field.SplitDateTime) && f.bound {
		var out []string
		for _, input := range field.inputNames() {
			out = append(out, first(f.lookup(f.values, input)))
		}
		return out
	}
	if f.bound {
		return append([]string(nil), f.lookup(f.values, name)...)
	}
	if field := f.field(name); field != nil {
		return field.initialValues()
	}
	return nil
}

func (f *Form) field(name string) *Field {
	for _, field := range f.fields {
		if field.Name == name {
			return field
		}
	}
	return nil
}

// BoundField is a read-only view of one form field for custom templates. The
// HTML-valued fields (Widget and LabelTag) are escaped strings; mark them safe
// in templates with |safe after trusting the generated markup.
type BoundField struct {
	Name       string
	HTMLName   string
	ID         string
	IDForLabel string
	Label      string
	LabelTag   string
	Help       string
	Required   bool
	Disabled   bool
	Type       string
	Value      string
	Values     []string
	Errors     []string
	HasErrors  bool
	Widget     string
	IsHidden   bool
}

// BoundFields returns every field as a BoundField for template rendering.
func (f *Form) BoundFields() []BoundField {
	out := make([]BoundField, 0, len(f.fields))
	for _, field := range f.fields {
		out = append(out, f.boundField(field))
	}
	return out
}

func (f *Form) boundField(field *Field) BoundField {
	name := f.htmlName(field.Name)
	id := f.htmlID(field.Name)
	widget, labelID := f.widget(field)
	errors := append([]string(nil), f.errors[field.Name]...)
	values := f.Values(field.Name)
	value := ""
	if len(values) > 0 {
		value = values[0]
	}
	return BoundField{
		Name:       field.Name,
		HTMLName:   name,
		ID:         id,
		IDForLabel: labelID,
		Label:      f.text(field.Label),
		LabelTag:   fmt.Sprintf(`<label for="%s">%s</label>`, html.EscapeString(labelID), html.EscapeString(f.text(field.Label))),
		Help:       f.text(field.Help),
		Required:   field.Required,
		Disabled:   field.Disabled,
		Type:       field.Type,
		Value:      value,
		Values:     values,
		Errors:     errors,
		HasErrors:  len(errors) > 0,
		Widget:     widget,
		IsHidden:   field.Input == InputHidden,
	}
}

// NonFieldErrors renders non-field validation messages.
func (f *Form) NonFieldErrors() string {
	var builder strings.Builder
	for _, message := range f.errors[""] {
		fmt.Fprintf(&builder, `<ul class="errorlist nonfield"><li>%s</li></ul>`, html.EscapeString(message))
	}
	return builder.String()
}

// AsDiv renders the form as a sequence of divs.
func (f *Form) AsDiv() string {
	var builder strings.Builder
	for _, field := range f.fields {
		builder.WriteString(f.fieldDiv(field, ""))
	}
	builder.WriteString(f.NonFieldErrors())
	return builder.String()
}

// AsP renders the form as a sequence of paragraphs, like Django's as_p.
func (f *Form) AsP() string {
	var builder strings.Builder
	builder.WriteString(f.NonFieldErrors())
	for _, field := range f.fields {
		bound := f.boundField(field)
		if bound.IsHidden {
			builder.WriteString(bound.Widget)
			continue
		}
		builder.WriteString(`<p class="form-row`)
		if bound.Disabled {
			builder.WriteString(` disabled`)
		}
		builder.WriteString(`">`)
		builder.WriteString(bound.LabelTag)
		builder.WriteString(bound.Widget)
		builder.WriteString(f.boundHelpAndErrors(bound))
		builder.WriteString(`</p>`)
	}
	return builder.String()
}

// AsUl renders the form as list items, like Django's as_ul.
func (f *Form) AsUl() string {
	var builder strings.Builder
	for _, message := range f.errors[""] {
		fmt.Fprintf(&builder, `<li class="errorlist nonfield">%s</li>`, html.EscapeString(message))
	}
	for _, field := range f.fields {
		bound := f.boundField(field)
		if bound.IsHidden {
			builder.WriteString(bound.Widget)
			continue
		}
		builder.WriteString(`<li class="form-row`)
		if bound.Disabled {
			builder.WriteString(` disabled`)
		}
		builder.WriteString(`">`)
		builder.WriteString(bound.LabelTag)
		builder.WriteString(bound.Widget)
		builder.WriteString(f.boundHelpAndErrors(bound))
		builder.WriteString(`</li>`)
	}
	return builder.String()
}

// AsTable renders the form as table rows, like Django's as_table.
func (f *Form) AsTable() string {
	var builder strings.Builder
	if nonField := f.NonFieldErrors(); nonField != "" {
		builder.WriteString(`<tr><td colspan="2">`)
		builder.WriteString(nonField)
		builder.WriteString(`</td></tr>`)
	}
	for _, field := range f.fields {
		bound := f.boundField(field)
		if bound.IsHidden {
			builder.WriteString(bound.Widget)
			continue
		}
		builder.WriteString(`<tr class="form-row`)
		if bound.Disabled {
			builder.WriteString(` disabled`)
		}
		builder.WriteString(`"><th>`)
		builder.WriteString(bound.LabelTag)
		builder.WriteString(`</th><td>`)
		builder.WriteString(bound.Widget)
		builder.WriteString(f.boundHelpAndErrors(bound))
		builder.WriteString(`</td></tr>`)
	}
	return builder.String()
}

func (f *Form) boundHelpAndErrors(bound BoundField) string {
	var builder strings.Builder
	if bound.Help != "" {
		fmt.Fprintf(&builder, `<p class="help">%s</p>`, html.EscapeString(bound.Help))
	}
	if len(bound.Errors) > 0 {
		builder.WriteString(`<ul class="errorlist">`)
		for _, message := range bound.Errors {
			fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(message))
		}
		builder.WriteString(`</ul>`)
	}
	return builder.String()
}

// FieldP renders one field as a paragraph row.
func (f *Form) FieldP(name string) (string, bool) {
	for _, field := range f.fields {
		if field.Name != name {
			continue
		}
		bound := f.boundField(field)
		return `<p class="form-row">` + bound.LabelTag + bound.Widget + f.boundHelpAndErrors(bound) + `</p>`, true
	}
	return "", false
}

// FieldUl renders one field as a list item.
func (f *Form) FieldUl(name string) (string, bool) {
	for _, field := range f.fields {
		if field.Name != name {
			continue
		}
		bound := f.boundField(field)
		return `<li class="form-row">` + bound.LabelTag + bound.Widget + f.boundHelpAndErrors(bound) + `</li>`, true
	}
	return "", false
}

// FieldTable renders one field as table cells.
func (f *Form) FieldTable(name string) (string, bool) {
	for _, field := range f.fields {
		if field.Name != name {
			continue
		}
		bound := f.boundField(field)
		return `<tr class="form-row"><th>` + bound.LabelTag + `</th><td>` + bound.Widget + f.boundHelpAndErrors(bound) + `</td></tr>`, true
	}
	return "", false
}

// FieldDiv renders one field as a div, like the matching row in AsDiv. The
// boolean is false when the form has no such field.
func (f *Form) FieldDiv(name string) (string, bool) {
	return f.FieldDivWith(name, "")
}

// FieldDivWith is FieldDiv with extra CSS classes on the row.
func (f *Form) FieldDivWith(name, classes string) (string, bool) {
	for _, field := range f.fields {
		if field.Name == name {
			return f.fieldDiv(field, classes), true
		}
	}
	return "", false
}

func (f *Form) fieldDiv(field *Field, classes string) string {
	if field.Input == InputHidden {
		return f.boundField(field).Widget
	}
	var builder strings.Builder
	builder.WriteString(`<div class="form-row`)
	if classes != "" {
		builder.WriteString(` `)
		builder.WriteString(html.EscapeString(classes))
	}
	builder.WriteString(`">`)
	widget, labelID := f.widget(field)
	fmt.Fprintf(&builder, `<label for="%s">%s</label>`, html.EscapeString(labelID), html.EscapeString(f.text(field.Label)))
	builder.WriteString(widget)
	if field.Help != "" {
		fmt.Fprintf(&builder, `<p class="help">%s</p>`, html.EscapeString(f.text(field.Help)))
	}
	for _, message := range f.errors[field.Name] {
		fmt.Fprintf(&builder, `<ul class="errorlist"><li>%s</li></ul>`, html.EscapeString(message))
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

// Media merges the assets of every field.
func (f *Form) Media() Media {
	var media Media
	seenCSS := make(map[string]bool)
	seenJS := make(map[string]bool)
	for _, field := range f.fields {
		for _, href := range field.Media.CSS {
			if !seenCSS[href] {
				seenCSS[href] = true
				media.CSS = append(media.CSS, href)
			}
		}
		for _, src := range field.Media.JS {
			if !seenJS[src] {
				seenJS[src] = true
				media.JS = append(media.JS, src)
			}
		}
	}
	return media
}

// String implements fmt.Stringer.
func (f *Form) String() string { return f.AsDiv() }

func (f *Form) splitDateTimeInputs(field *Field) string {
	dateName := f.htmlName(field.Name + "_date")
	timeName := f.htmlName(field.Name + "_time")
	dateID := f.htmlID(field.Name + "_date")
	timeID := f.htmlID(field.Name + "_time")
	dateValue, timeValue := "", ""
	if f.bound {
		if values := f.lookup(f.values, field.Name+"_date"); len(values) > 0 {
			dateValue = values[0]
		}
		if values := f.lookup(f.values, field.Name+"_time"); len(values) > 0 {
			timeValue = values[0]
		}
	} else if stamp, ok := initialTime(field.Initial); ok {
		dateValue = stamp.Format("2006-01-02")
		timeValue = stamp.Format("15:04:05")
	}
	return fmt.Sprintf(`<span class="split-datetime"><input type="date" id="%s" name="%s" value="%s"%s> <input type="time" id="%s" name="%s" value="%s" step="1"%s></span>`,
		html.EscapeString(dateID), html.EscapeString(dateName), html.EscapeString(dateValue), renderAttrs(field),
		html.EscapeString(timeID), html.EscapeString(timeName), html.EscapeString(timeValue), renderAttrs(field))
}

func (f *Form) htmlName(name string) string {
	if f.prefix == "" {
		return name
	}
	return f.prefix + "-" + name
}

func (f *Form) htmlID(name string) string {
	if f.prefix == "" {
		return "id_" + name
	}
	return "id_" + f.prefix + "-" + name
}

func (f *Form) HasChanged(name string) bool {
	if !f.bound {
		return false
	}
	field := f.field(name)
	if field == nil || field.Disabled {
		return false
	}
	if field.Type == TypeFile || field.Type == TypeImage {
		return len(f.uploaded[name]) > 0 || len(f.uploaded[f.htmlName(name)]) > 0
	}
	if field.multi != nil {
		return f.multiChanged(field)
	}
	if field.SplitDateTime {
		initial := ""
		if stamp, ok := initialTime(field.Initial); ok {
			initial = stamp.Format("2006-01-02 15:04:05")
		}
		current := strings.TrimSpace(first(f.lookup(f.values, name+"_date")) + " " + first(f.lookup(f.values, name+"_time")))
		return initial != current && initial != current+":00"
	}
	submitted := f.lookup(f.values, name)
	initial := field.initialValues()
	if field.Type == TypeBoolean {
		truth := func(values []string) bool {
			value := first(values)
			return value == "on" || value == "true" || value == "1" || value == "yes"
		}
		return truth(initial) != truth(submitted)
	}
	if field.Type == TypeMultipleChoice || field.Type == TypeModelMultiple {
		a, b := append([]string(nil), initial...), append([]string(nil), submitted...)
		sort.Strings(a)
		sort.Strings(b)
		return strings.Join(a, "\x00") != strings.Join(b, "\x00")
	}
	return first(initial) != first(submitted)
}

// Changed reports which bound fields differ from their initial values.
func (f *Form) Changed() map[string]bool {
	out := make(map[string]bool)
	if !f.bound {
		return out
	}
	for _, field := range f.fields {
		if f.HasChanged(field.Name) {
			out[field.Name] = true
		}
	}
	return out
}

func renderAttrs(field *Field) string {
	if len(field.Attrs) == 0 && !field.Disabled {
		return ""
	}
	skip := map[string]bool{
		"id": true, "name": true, "type": true, "value": true,
		"checked": true, "selected": true, "multiple": true,
	}
	keys := make([]string, 0, len(field.Attrs))
	for key := range field.Attrs {
		if field.Disabled && strings.EqualFold(key, "disabled") {
			continue
		}
		if !skip[strings.ToLower(key)] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var builder strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&builder, ` %s="%s"`, html.EscapeString(key), html.EscapeString(field.Attrs[key]))
	}
	if field.Disabled {
		builder.WriteString(` disabled`)
	}
	return builder.String()
}

// requiredWidget returns the field to render, adding the required attribute
// when the browser can enforce it.
func (f *Form) requiredWidget(field *Field) *Field {
	if f.OmitRequiredAttribute || !field.Required || field.Disabled || field.Type == TypeNullBoolean {
		return field
	}
	// A file input cannot be prefilled, so requiring it would force a new
	// upload when editing.
	if (field.Type == TypeFile || field.Type == TypeImage) && field.Initial != nil {
		return field
	}
	clone := *field
	clone.Attrs = map[string]string{"required": "required"}
	for key, value := range field.Attrs {
		clone.Attrs[key] = value
	}
	return &clone
}

func renderWidget(field *Field, values []string, name, id string, ctx context.Context) string {
	if field.Widget != nil {
		return field.Widget(ctx, values, name, id)
	}
	value := ""
	if len(values) > 0 {
		value = values[0]
	}
	escaped := html.EscapeString(value)
	switch field.Input {
	case InputHidden:
		return hiddenInput(values, name, id)
	case InputTextarea:
		return fmt.Sprintf(`<textarea id="%s" name="%s" rows="10" cols="40"%s>%s</textarea>`, id, name, renderAttrs(field), escaped)
	case InputPassword:
		return fmt.Sprintf(`<input type="password" id="%s" name="%s"%s>`, id, name, renderAttrs(field))
	case InputRadio, InputCheckbox:
		choices := field.Choices
		if field.Model != nil {
			choices = field.modelOptions(ctx)
		}
		kind := "radio"
		if field.Input == InputCheckbox {
			kind = "checkbox"
		}
		if field.Model == nil {
			translated := make([]Choice, len(choices))
			for i, choice := range choices {
				translated[i] = Choice{Value: choice.Value, Label: translateText(ctx, choice.Label)}
			}
			choices = translated
		}
		return renderChoiceInputs(field, choices, values, name, id, kind)
	}
	switch field.Type {
	case TypeModelChoice, TypeModelMultiple:
		options := field.modelOptions(ctx)
		multiple := ""
		if field.Type == TypeModelMultiple {
			multiple = " multiple"
		}
		var builder strings.Builder
		fmt.Fprintf(&builder, `<select id="%s" name="%s"%s%s>`, id, name, multiple, renderAttrs(field))
		if field.Type == TypeModelChoice {
			builder.WriteString(blankOption(field.EmptyLabel, options))
		}
		for _, option := range options {
			selected := ""
			for _, candidate := range values {
				if candidate == option.Value {
					selected = " selected"
					break
				}
			}
			fmt.Fprintf(&builder, `<option value="%s"%s>%s</option>`,
				html.EscapeString(option.Value), selected, html.EscapeString(option.Label))
		}
		builder.WriteString(`</select>`)
		return builder.String()
	case TypeFile, TypeImage:
		accept := ""
		if field.Type == TypeImage {
			accept = ` accept="image/*"`
		} else if field.Accept != "" {
			accept = ` accept="` + html.EscapeString(field.Accept) + `"`
		}
		return fmt.Sprintf(`<input type="file" id="%s" name="%s"%s%s>`, id, name, accept, renderAttrs(field))
	}
	switch field.Type {
	case TypeText:
		limit := ""
		if field.MaxLength > 0 {
			limit = fmt.Sprintf(` maxlength="%d"`, field.MaxLength)
		}
		return fmt.Sprintf(`<textarea id="%s" name="%s" rows="10" cols="40"%s%s>%s</textarea>`, id, name, limit, renderAttrs(field), escaped)
	case TypeBoolean:
		checked := ""
		if isChecked(value) {
			checked = " checked"
		}
		return fmt.Sprintf(`<input type="checkbox" id="%s" name="%s"%s%s>`, id, name, checked, renderAttrs(field))
	case TypeNullBoolean:
		var builder strings.Builder
		fmt.Fprintf(&builder, `<select id="%s" name="%s"%s>`, id, name, renderAttrs(field))
		for _, choice := range []Choice{{Value: "unknown", Label: "Unknown"}, {Value: "true", Label: "Yes"}, {Value: "false", Label: "No"}} {
			selected := ""
			if choice.Value == value || (choice.Value == "unknown" && value != "true" && value != "false") {
				selected = " selected"
			}
			fmt.Fprintf(&builder, `<option value="%s"%s>%s</option>`, choice.Value, selected, html.EscapeString(translate(ctx, choice.Label)))
		}
		builder.WriteString(`</select>`)
		return builder.String()
	case TypeJSON:
		return fmt.Sprintf(`<textarea id="%s" name="%s" rows="10" cols="40"%s>%s</textarea>`, id, name, renderAttrs(field), escaped)
	case TypeChoice, TypeMultipleChoice:
		var builder strings.Builder
		multiple := ""
		if field.Type == TypeMultipleChoice {
			multiple = selectMultiple
		}
		fmt.Fprintf(&builder, `<select id="%s" name="%s"%s%s>`, id, name, multiple, renderAttrs(field))
		if field.EmptyLabel != "" && multiple == "" {
			builder.WriteString(blankOption(field.EmptyLabel, field.Choices))
		}
		for _, choice := range field.Choices {
			selected := ""
			if choice.Value == value || (multiple != "" && slices.Contains(values, choice.Value)) {
				selected = " selected"
			}
			fmt.Fprintf(&builder, `<option value="%s"%s>%s</option>`,
				html.EscapeString(choice.Value), selected, html.EscapeString(translateText(ctx, choice.Label)))
		}
		builder.WriteString(`</select>`)
		return builder.String()
	case TypePassword:
		return fmt.Sprintf(`<input type="password" id="%s" name="%s"%s>`, id, name, renderAttrs(field))
	}
	inputType := "text"
	switch field.Type {
	case TypeEmail:
		inputType = "email"
	case TypeInteger:
		inputType = "number"
	case TypeFloat:
		inputType = "number"
	case TypeDate:
		inputType = "date"
	case TypeDateTime:
		inputType = "datetime-local"
	case TypeTime:
		inputType = "time"
	case TypeDuration:
		inputType = "text"
	case TypeIP:
		inputType = "text"
	case TypeURL:
		inputType = "url"
	case TypeDecimal:
		inputType = "number"
	}
	step := ""
	if field.Type == TypeFloat {
		step = ` step="any"`
	}
	// Browsers reject seconds unless the step allows them.
	if field.Type == TypeTime || field.Type == TypeDateTime && len(escaped) > len("2006-01-02T15:04") {
		step = ` step="1"`
	}
	if field.Type == TypeDecimal {
		step = ` step="any"`
		if field.DecimalPlaces > 0 {
			step = ` step="0.` + strings.Repeat("0", field.DecimalPlaces-1) + `1"`
		}
	}
	maxLength := ""
	if field.MaxLength > 0 {
		maxLength = fmt.Sprintf(` maxlength="%d"`, field.MaxLength)
	}
	return fmt.Sprintf(`<input type="%s" id="%s" name="%s" value="%s"%s%s%s>`,
		inputType, id, name, escaped, maxLength, step, renderAttrs(field))
}
