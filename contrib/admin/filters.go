package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
)

// errInvalidFilter marks user-supplied filter values that should produce a
// 400 response instead of a server error.
var errInvalidFilter = errors.New("admin: invalid filter value")

var filterLookupPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// FilterChoice is one option in a changelist filter.
type FilterChoice struct {
	Value string
	Label string
}

// Filter describes a custom changelist filter. A filter either names a model
// Field filtered with an optional ORM Lookup suffix, or is handled by
// TypedHooks.ApplyFilter. Choices may be supplied directly or computed per
// request. When Choices is nil and Field is set, choices are derived from the
// field's values.
type Filter struct {
	// Name is the query-string parameter and stable filter identifier.
	Name string
	// Title is the visible label. Empty defaults to Name.
	Title string
	// Field is the model field to filter on.
	Field string
	// Lookup is an optional ORM lookup suffix such as "gte" or "icontains".
	// Empty means exact, except for date fields where date keywords and ISO
	// dates use day/range semantics.
	Lookup string
	// Choices returns the filter options for the current request.
	Choices func(ctx context.Context) ([]FilterChoice, error)
	// Input selects the HTML control ("select", "text", "date" or "number").
	// An empty value infers select when choices exist and text otherwise.
	Input string
}

type filterSpec struct {
	filter   Filter
	field    orm.SchemaField
	hasField bool
	custom   bool
	choices  []FilterChoice
	input    string
}

func validateFilterInput(input string) bool {
	switch input {
	case "", "select", "text", "date", "number":
		return true
	}
	return false
}

func validateCustomFilter(filter Filter, fields map[string]orm.SchemaField, canApply bool) error {
	name := strings.TrimSpace(filter.Name)
	if name == "" {
		return fmt.Errorf("admin: a custom filter has an empty Name")
	}
	if name != filter.Name {
		return fmt.Errorf("admin: custom filter name %q has surrounding whitespace", filter.Name)
	}
	if !validateFilterInput(filter.Input) {
		return fmt.Errorf("admin: custom filter %q has unknown Input %q", filter.Name, filter.Input)
	}
	if filter.Field != "" {
		if _, ok := fields[filter.Field]; !ok {
			return fmt.Errorf("admin: custom filter %q references unknown field %q", filter.Name, filter.Field)
		}
	}
	if filter.Lookup != "" && !filterLookupPattern.MatchString(filter.Lookup) {
		return fmt.Errorf("admin: custom filter %q has invalid Lookup %q", filter.Name, filter.Lookup)
	}
	if filter.Field == "" && !canApply {
		return fmt.Errorf("admin: custom filter %q needs a Field or TypedHooks.ApplyFilter", filter.Name)
	}
	return nil
}

func ensureAllChoice(choices []FilterChoice) []FilterChoice {
	for _, choice := range choices {
		if choice.Value == "" {
			return choices
		}
	}
	out := make([]FilterChoice, 0, len(choices)+1)
	out = append(out, FilterChoice{Value: "", Label: "All"})
	for _, choice := range choices {
		label := choice.Label
		if label == "" {
			label = choice.Value
		}
		out = append(out, FilterChoice{Value: choice.Value, Label: label})
	}
	return out
}

func dateFilterChoices() []FilterChoice {
	return []FilterChoice{
		{Value: "", Label: "All"},
		{Value: "today", Label: "Today"},
		{Value: "past7", Label: "Past 7 days"},
		{Value: "month", Label: "This month"},
		{Value: "year", Label: "This year"},
	}
}

func (admin *ModelAdmin) filterFieldChoices(ctx context.Context, field orm.SchemaField) ([]FilterChoice, error) {
	switch field.Type {
	case "BooleanField":
		return []FilterChoice{{Value: "", Label: "All"}, {Value: "true", Label: "Yes"}, {Value: "false", Label: "No"}}, nil
	case "":
		return nil, nil
	case "DateField", "DateTimeField":
		return dateFilterChoices(), nil
	}
	if len(field.Choices) > 0 {
		choices := make([]FilterChoice, 0, len(field.Choices)+1)
		choices = append(choices, FilterChoice{Value: "", Label: "All"})
		for _, choice := range field.Choices {
			choices = append(choices, FilterChoice{Value: choice.Value, Label: choice.Label})
		}
		return choices, nil
	}
	if field.TargetTable != "" {
		site := admin.Site
		if site == nil {
			site = DefaultSite
		}
		for _, candidate := range site.Registered() {
			if candidate.Schema.Table != field.TargetTable {
				continue
			}
			columns := candidate.ListDisplayFor(ctx)
			labelColumn := ""
			for _, name := range candidate.Options.ListDisplayLinks {
				if field, ok := candidate.Field(name); ok && !field.PrimaryKey {
					labelColumn = name
					break
				}
			}
			if labelColumn == "" {
				for _, name := range columns {
					if field, ok := candidate.Field(name); ok && !field.PrimaryKey {
						labelColumn = name
						break
					}
				}
			}
			if labelColumn == "" && len(columns) > 0 {
				labelColumn = columns[0]
			}
			rows, _, err := candidate.listRows(ctx, listQuery{
				Limit:   200,
				Columns: columns,
			})
			if err != nil {
				return nil, err
			}
			choices := make([]FilterChoice, 0, len(rows)+1)
			choices = append(choices, FilterChoice{Value: "", Label: "All"})
			for _, row := range rows {
				value := strconv.FormatInt(toInt64(row["__id"]), 10)
				label := value
				if labelColumn != "" {
					if rendered := candidate.displayColumn(labelColumn, row[labelColumn]); rendered != "" && rendered != "-" {
						label = rendered
					}
				}
				choices = append(choices, FilterChoice{Value: value, Label: label})
			}
			return choices, nil
		}
		return nil, nil
	}
	switch field.Type {
	case "TextField", "FileField", "ImageField", "DurationField", "TimeField",
		"JSONField", "BinaryField", "ArrayField", "HStoreField", "RangeField",
		"GeometryField", "PointField", "RasterField", "VectorField":
		return nil, nil
	}
	if admin.isSensitive(field.Name) {
		return nil, nil
	}
	return admin.distinctFilterChoices(ctx, field)
}

func (admin *ModelAdmin) distinctFilterChoices(ctx context.Context, field orm.SchemaField) ([]FilterChoice, error) {
	if admin.distinctValues == nil {
		return nil, nil
	}
	values, err := admin.distinctValues(ctx, field.Name)
	if err != nil {
		// A filter control should not break the changelist; fall back to text.
		return nil, nil
	}
	if len(values) > 200 {
		return nil, nil
	}
	choices := make([]FilterChoice, 0, len(values)+1)
	choices = append(choices, FilterChoice{Value: "", Label: "All"})
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		if raw == nil {
			continue
		}
		value := filterString(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		label := admin.displayFieldValue(field.Name, raw)
		if label == "" {
			label = value
		}
		choices = append(choices, FilterChoice{Value: value, Label: label})
	}
	if len(choices) <= 1 {
		return nil, nil
	}
	return choices, nil
}

func filterString(raw any) string {
	switch typed := raw.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	case time.Time:
		return typed.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(raw)
	}
}

func (admin *ModelAdmin) filterChoices(ctx context.Context, name string) []FilterChoice {
	field, ok := admin.Field(name)
	if !ok {
		return nil
	}
	choices, err := admin.filterFieldChoices(ctx, field)
	if err != nil {
		return nil
	}
	return choices
}

func (admin *ModelAdmin) resolveFilters(ctx context.Context) ([]filterSpec, error) {
	fields := make(map[string]orm.SchemaField, len(admin.Schema.Fields))
	for _, field := range admin.Schema.Fields {
		fields[field.Name] = field
	}
	specs := make([]filterSpec, 0, len(admin.ListFilterFor(ctx))+len(admin.CustomFiltersFor(ctx)))
	seen := make(map[string]bool)
	for _, name := range admin.ListFilterFor(ctx) {
		if strings.TrimSpace(name) == "" || seen[name] {
			continue
		}
		field, ok := fields[name]
		if !ok {
			continue
		}
		seen[name] = true
		choices, err := admin.filterFieldChoices(ctx, field)
		if err != nil {
			return nil, err
		}
		specs = append(specs, filterSpec{
			filter:   Filter{Name: name, Title: admin.LabelForField(name)},
			field:    field,
			hasField: true,
			choices:  choices,
		})
	}
	for _, custom := range admin.CustomFiltersFor(ctx) {
		if err := validateCustomFilter(custom, fields, admin.canApplyFilter); err != nil {
			return nil, err
		}
		if seen[custom.Name] {
			return nil, fmt.Errorf("admin: filter %q is defined more than once", custom.Name)
		}
		seen[custom.Name] = true
		if custom.Title == "" {
			custom.Title = admin.LabelForField(custom.Name)
		}
		spec := filterSpec{filter: custom, custom: true, input: custom.Input}
		if custom.Field != "" {
			spec.field = fields[custom.Field]
			spec.hasField = true
		}
		if custom.Choices != nil {
			choices, err := custom.Choices(ctx)
			if err != nil {
				return nil, err
			}
			spec.choices = ensureAllChoice(choices)
		} else if spec.hasField {
			choices, err := admin.filterFieldChoices(ctx, spec.field)
			if err != nil {
				return nil, err
			}
			spec.choices = choices
		}
		if spec.input == "" {
			if len(spec.choices) > 0 {
				spec.input = "select"
			} else {
				spec.input = "text"
			}
		}
		if spec.input == "select" && len(spec.choices) == 0 {
			spec.choices = []FilterChoice{{Value: "", Label: "All"}}
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func (admin *ModelAdmin) renderFilter(ctx context.Context, name, current string) string {
	spec := filterSpec{
		filter:  Filter{Name: name, Title: admin.LabelForField(name)},
		choices: admin.filterChoices(ctx, name),
	}
	if field, ok := admin.Field(name); ok {
		spec.field = field
		spec.hasField = true
	}
	return admin.renderFilterSpec(ctx, spec, current)
}

func (admin *ModelAdmin) renderFilterSpec(ctx context.Context, spec filterSpec, current string) string {
	input := spec.input
	if input == "" {
		if len(spec.choices) > 0 {
			input = "select"
		} else {
			input = "text"
		}
	}
	label := spec.filter.Title
	if label == "" {
		label = admin.LabelForField(spec.filter.Name)
	}
	name := spec.filter.Name
	prefix := `<label class="filter-field"><span class="filter-label">` + html.EscapeString(label) + `</span>`
	if input == "select" {
		var builder strings.Builder
		builder.WriteString(prefix)
		builder.WriteString(`<select class="filter-select" data-auto-submit="1" name="`)
		builder.WriteString(html.EscapeString(name))
		builder.WriteString(`" aria-label="`)
		builder.WriteString(html.EscapeString(label))
		builder.WriteString(`">`)
		for _, choice := range spec.choices {
			builder.WriteString(`<option value="`)
			builder.WriteString(html.EscapeString(choice.Value))
			builder.WriteString(`"`)
			if choice.Value == current {
				builder.WriteString(` selected`)
			}
			builder.WriteString(`>`)
			builder.WriteString(html.EscapeString(choice.Label))
			builder.WriteString(`</option>`)
		}
		builder.WriteString(`</select></label>`)
		return builder.String()
	}
	return prefix + `<input type="` + html.EscapeString(input) + `" class="filter-text" name="` + html.EscapeString(name) +
		`" aria-label="` + html.EscapeString(label) + `" value="` +
		html.EscapeString(current) + `" placeholder="` + html.EscapeString(label) + `"></label>`
}

// applyFilterValue applies a built-in or custom field filter to base.
func applyFilterValue[T any](base *orm.QuerySet[T], field orm.SchemaField, lookup, raw string) (*orm.QuerySet[T], error) {
	if field.Type == "DateField" || field.Type == "DateTimeField" {
		return applyDateFilter(base, field, lookup, raw)
	}
	value, err := filterValue(field, raw)
	if err != nil {
		return nil, err
	}
	name := field.Name
	if lookup != "" {
		name += "__" + lookup
	}
	return base.Filter(name, value), nil
}

func applyDateFilter[T any](base *orm.QuerySet[T], field orm.SchemaField, lookup, raw string) (*orm.QuerySet[T], error) {
	raw = strings.TrimSpace(raw)
	if lookup != "" {
		switch lookup {
		case "year", "month", "day", "hour", "minute", "second", "week", "quarter",
			"iso_year", "iso_week", "day_of_year", "week_day":
			value, err := strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("%w: %s expects an integer", errInvalidFilter, field.Name)
			}
			return base.Filter(field.Name+"__"+lookup, value), nil
		case "isnull":
			switch strings.ToLower(raw) {
			case "true", "1", "on":
				return base.Filter(field.Name+"__isnull", true), nil
			case "false", "0", "off":
				return base.Filter(field.Name+"__isnull", false), nil
			}
			return nil, fmt.Errorf("%w: %s expects a boolean", errInvalidFilter, field.Name)
		}
		stamp, err := parseFilterDate(raw, field.Name)
		if err != nil {
			return nil, err
		}
		return base.Filter(field.Name+"__"+lookup, stamp), nil
	}
	keyword := strings.ToLower(raw)
	if start, end, ok := dateFilterRange(keyword, time.Now().UTC()); ok {
		return base.Filter(field.Name+"__gte", start).Filter(field.Name+"__lt", end), nil
	}
	stamp, hasTime, err := parseFilterDateWithTime(raw, field.Name)
	if err != nil {
		return nil, err
	}
	if hasTime {
		return base.Filter(field.Name, stamp), nil
	}
	start := time.Date(stamp.Year(), stamp.Month(), stamp.Day(), 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	return base.Filter(field.Name+"__gte", start).Filter(field.Name+"__lt", end), nil
}

func dateFilterRange(keyword string, now time.Time) (time.Time, time.Time, bool) {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch keyword {
	case "today":
		return day, day.AddDate(0, 0, 1), true
	case "past7":
		return day.AddDate(0, 0, -6), day.AddDate(0, 0, 1), true
	case "month":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), true
	case "year":
		start := time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(1, 0, 0), true
	}
	return time.Time{}, time.Time{}, false
}

func parseFilterDate(raw, fieldName string) (time.Time, error) {
	stamp, _, err := parseFilterDateWithTime(raw, fieldName)
	return stamp, err
}

func parseFilterDateWithTime(raw, fieldName string) (time.Time, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false, fmt.Errorf("%w: %s is empty", errInvalidFilter, fieldName)
	}
	hasTime := strings.ContainsAny(raw, "Tt:") || strings.Contains(raw, " ")
	for _, layout := range []string{
		"2006-01-02",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	} {
		if stamp, err := time.Parse(layout, raw); err == nil {
			if layout == "2006-01-02" {
				hasTime = false
			}
			return stamp.UTC(), hasTime, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("%w: %s has an invalid date %q", errInvalidFilter, fieldName, raw)
}

func filterValue(field orm.SchemaField, raw string) (any, error) {
	switch field.Type {
	case "IntegerField", "BigIntegerField", "SmallIntegerField",
		"PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField",
		"AutoField", "BigAutoField", "SmallAutoField",
		"ForeignKey", "OneToOne":
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: %s expects an integer", errInvalidFilter, field.Name)
		}
		return value, nil
	case "BooleanField":
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "true", "1", "on":
			return true, nil
		case "false", "0", "off":
			return false, nil
		}
		return nil, fmt.Errorf("%w: %s expects a boolean", errInvalidFilter, field.Name)
	case "FloatField", "DecimalField":
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: %s expects a number", errInvalidFilter, field.Name)
		}
		return value, nil
	}
	return raw, nil
}
