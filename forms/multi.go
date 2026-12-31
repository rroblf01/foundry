package forms

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/formats"
	"github.com/rroblf01/foundry/v3/i18n"
)

// More field types.
const (
	TypeMulti       = "multi"
	TypeNullBoolean = "null_boolean"
)

// NullBooleanField is a select of unknown, yes and no. The cleaned value is
// true, false or nil. ModelForm uses it for nullable boolean fields.
func NullBooleanField(name string, opts ...Option) *Field {
	return newField(TypeNullBoolean, name, opts...)
}

type multiSpec struct {
	suffixes []string
	parts    func(ctx context.Context, field *Field) []*Field
	compress func(values []any) (any, error)
	// decompress splits an initial value into one value per part.
	decompress func(initial any) []any
}

// MultiValueField is Django's MultiValueField and MultiWidget in one: parts
// are cleaned on their own, submitted as name_0, name_1 and so on, and joined
// by compress. A Required field needs every part; otherwise compress receives
// nil for the empty ones and is not called when all are empty. The cleaned
// value of an empty field is nil.
//
//	forms.MultiValueField("phone",
//		[]*forms.Field{forms.Char("code"), forms.Char("number")},
//		func(v []any) (any, error) { return fmt.Sprint(v[0], "-", v[1]), nil },
//		forms.Decompress(func(initial any) []any { ... }))
func MultiValueField(name string, parts []*Field, compress func([]any) (any, error), opts ...Option) *Field {
	suffixes := make([]string, len(parts))
	for i := range parts {
		suffixes[i] = "_" + strconv.Itoa(i)
	}
	field := newField(TypeMulti, name)
	field.multi = &multiSpec{
		suffixes: suffixes,
		parts:    func(context.Context, *Field) []*Field { return parts },
		compress: compress,
		decompress: func(initial any) []any {
			value := reflect.ValueOf(initial)
			if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
				return nil
			}
			out := make([]any, value.Len())
			for i := range out {
				out[i] = value.Index(i).Interface()
			}
			return out
		},
	}
	for _, option := range opts {
		option(field)
	}
	return field
}

// Decompress sets how a MultiValueField splits its initial value into parts.
// Initial slices are split without it.
func Decompress(fn func(initial any) []any) Option {
	return func(f *Field) {
		if f.multi != nil {
			f.multi.decompress = fn
		}
	}
}

// SelectDateWidget renders a Date field as year, month and day selects,
// submitted as name_year, name_month and name_day. Without years it offers the
// current one and the nine after it.
func SelectDateWidget(years ...int) Option {
	return func(f *Field) {
		f.multi = &multiSpec{
			suffixes: []string{"_year", "_month", "_day"},
			parts: func(ctx context.Context, field *Field) []*Field {
				return selectDateParts(ctx, field, years)
			},
			compress: compressDate,
			decompress: func(initial any) []any {
				if stamp, ok := initialTime(initial); ok && !stamp.IsZero() {
					return []any{stamp.Year(), int(stamp.Month()), stamp.Day()}
				}
				return nil
			},
		}
	}
}

func selectDateParts(ctx context.Context, field *Field, years []int) []*Field {
	choices := func(values []int, label func(int) string) []Choice {
		out := make([]Choice, 0, len(values)+1)
		out = append(out, Choice{Value: "", Label: "---"})
		for _, value := range values {
			out = append(out, Choice{Value: strconv.Itoa(value), Label: label(value)})
		}
		return out
	}
	offered := append([]int(nil), years...)
	if len(offered) == 0 {
		for year := time.Now().Year(); len(offered) < 10; year++ {
			offered = append(offered, year)
		}
	}
	// A stored year outside the list must stay selectable.
	if stamp, ok := initialTime(derefInitial(field.Initial)); ok && !stamp.IsZero() {
		found := false
		for _, year := range offered {
			found = found || year == stamp.Year()
		}
		if !found {
			offered = append([]int{stamp.Year()}, offered...)
		}
	}
	months := formats.ForLocale(i18n.LocaleFrom(ctx)).Months
	numbers := func(count int) []int {
		out := make([]int, count)
		for i := range out {
			out[i] = i + 1
		}
		return out
	}
	part := func(name string, values []Choice) *Field {
		return ChoiceField(name, Options(values...))
	}
	return []*Field{
		part("year", choices(offered, strconv.Itoa)),
		part("month", choices(numbers(12), func(month int) string { return months[month-1] })),
		part("day", choices(numbers(31), strconv.Itoa)),
	}
}

func compressDate(values []any) (any, error) {
	numbers := make([]int, 3)
	for i, value := range values {
		text, _ := value.(string)
		number, err := strconv.Atoi(text)
		if err != nil {
			return nil, errInvalidDate
		}
		numbers[i] = number
	}
	date := time.Date(numbers[0], time.Month(numbers[1]), numbers[2], 0, 0, 0, 0, time.UTC)
	if date.Year() != numbers[0] || int(date.Month()) != numbers[1] || date.Day() != numbers[2] {
		return nil, errInvalidDate
	}
	return date, nil
}

type messageError string

func (e messageError) Error() string { return string(e) }

const errInvalidDate = messageError("Enter a valid date.")

// inputNames lists the names a field submits.
func (f *Field) inputNames() []string {
	switch {
	case f.multi != nil:
		names := make([]string, len(f.multi.suffixes))
		for i, suffix := range f.multi.suffixes {
			names[i] = f.Name + suffix
		}
		return names
	case f.SplitDateTime:
		return []string{f.Name + "_date", f.Name + "_time"}
	}
	return []string{f.Name}
}

func (f *Form) cleanMulti(field *Field) (any, string) {
	parts := field.multi.parts(f.ctx, field)
	raw := make([][]string, len(parts))
	filled := 0
	for i, suffix := range field.multi.suffixes {
		raw[i] = f.lookup(f.values, field.Name+suffix)
		if strings.TrimSpace(strings.Join(raw[i], "")) != "" {
			filled++
		}
	}
	if filled == 0 {
		if field.Required {
			return nil, field.message(f.ctx, "This field is required.")
		}
		return nil, ""
	}
	if field.Required && filled < len(parts) {
		return nil, field.message(f.ctx, "This field is required.")
	}
	values := make([]any, len(parts))
	for i, part := range parts {
		if strings.TrimSpace(strings.Join(raw[i], "")) == "" {
			if part.Required {
				return nil, field.message(f.ctx, "Enter a complete value.")
			}
			continue
		}
		value, message := part.cleanWithContext(f.ctx, raw[i])
		if message != "" {
			return nil, message
		}
		for _, validator := range part.Validators {
			if err := validator(value); err != nil {
				return nil, part.validatorMessage(f.ctx, err)
			}
		}
		values[i] = value
	}
	value, err := field.multi.compress(values)
	if err != nil {
		return nil, field.validatorMessage(f.ctx, err)
	}
	return value, ""
}

// partValues returns what each input of a multi-part field shows.
func (f *Form) partValues(field *Field, parts []*Field) []string {
	out := make([]string, len(parts))
	if f.bound && !field.Disabled {
		for i, suffix := range field.multi.suffixes {
			out[i] = first(f.lookup(f.values, field.Name+suffix))
		}
		return out
	}
	var initial []any
	if value := derefInitial(field.Initial); value != nil {
		initial = field.multi.decompress(value)
	}
	for i, part := range parts {
		if i < len(initial) && initial[i] != nil {
			clone := *part
			clone.Initial = initial[i]
			out[i] = first(clone.initialValues())
		}
	}
	return out
}

func (f *Form) multiInputs(field *Field) string {
	parts := field.multi.parts(f.ctx, field)
	values := f.partValues(field, parts)
	required := f.requiredWidget(field).Attrs["required"] != ""
	var builder strings.Builder
	builder.WriteString(`<span class="multi-widget">`)
	for i, part := range parts {
		clone := *part
		clone.Disabled = field.Disabled
		clone.Attrs = make(map[string]string)
		for key, value := range part.Attrs {
			clone.Attrs[key] = value
		}
		for key, value := range field.Attrs {
			clone.Attrs[key] = value
		}
		if required {
			clone.Attrs["required"] = "required"
		}
		if i > 0 {
			builder.WriteString(" ")
		}
		name := field.Name + field.multi.suffixes[i]
		builder.WriteString(renderWidget(&clone, []string{values[i]}, f.htmlName(name), f.htmlID(name), f.ctx))
	}
	builder.WriteString(`</span>`)
	return builder.String()
}

// widget renders the inputs of a field and returns the id its label points to.
func (f *Form) widget(field *Field) (string, string) {
	switch {
	case field.Widget == nil && field.multi != nil:
		return f.multiInputs(field), f.htmlID(field.Name + field.multi.suffixes[0])
	case field.Widget == nil && field.SplitDateTime:
		return f.splitDateTimeInputs(field), f.htmlID(field.Name + "_date")
	}
	id := f.htmlID(field.Name)
	return renderWidget(f.requiredWidget(field), f.Values(field.Name), f.htmlName(field.Name), id, f.ctx), id
}

func (f *Form) multiChanged(field *Field) bool {
	parts := field.multi.parts(f.ctx, field)
	initial := *f
	initial.bound = false
	before, after := initial.partValues(field, parts), f.partValues(field, parts)
	return strings.Join(before, "\x00") != strings.Join(after, "\x00")
}
