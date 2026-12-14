package views

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// RedirectViewOptions configures RedirectView.
type RedirectViewOptions struct {
	Target    func(*web.Request) string
	Permanent bool
}

// RedirectView redirects to a per-request target.
func RedirectView(options RedirectViewOptions) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if options.Target == nil {
			web.ServerError(w, r, fmt.Errorf("views: RedirectView needs a Target"))
			return
		}
		target := options.Target(r)
		if target == "" {
			web.NotFound(w, r)
			return
		}
		Redirect(w, r, target, options.Permanent)
	}
}

// DateValue exposes numeric date parts for archive templates.
type DateValue struct {
	Time  time.Time
	Year  int
	Month int
	Day   int
}

func dateValues(values []time.Time) []DateValue {
	out := make([]DateValue, len(values))
	for i, value := range values {
		out[i] = DateValue{Time: value, Year: value.Year(), Month: int(value.Month()), Day: value.Day()}
	}
	return out
}

// DateViewOptions shared by date-based archive views.
type DateViewOptions[T any] struct {
	Template    string
	Queryset    func(*web.Request) *orm.QuerySet[T]
	DateField   string
	AllowEmpty  bool
	AllowFuture bool
	Context     func(*web.Request) templates.D
}

// ArchiveIndexViewOptions configures ArchiveIndexView.
type ArchiveIndexViewOptions[T any] struct {
	DateViewOptions[T]
}

// ArchiveIndexView renders the newest object and the list of years.
func ArchiveIndexView[T any](options ArchiveIndexViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		dateList, err := qs.Dates(r.Context(), options.DateField, "year")
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		latest, err := qs.OrderBy("-" + options.DateField).Limit(1).All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if len(latest) == 0 && !options.AllowEmpty {
			web.NotFound(w, r)
			return
		}
		data := templates.D{"date_list": dateValues(dateList)}
		if len(latest) > 0 {
			data["latest"] = &latest[0]
		}
		renderDateView(w, r, options.Template, options.Context, data)
	}
}

// YearArchiveViewOptions configures YearArchiveView.
type YearArchiveViewOptions[T any] struct {
	DateViewOptions[T]
}

// YearArchiveView renders objects for a year and the months in that year.
func YearArchiveView[T any](options YearArchiveViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		year, ok := parseYear(w, r)
		if !ok {
			return
		}
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		qs = qs.Filter(options.DateField+"__year", year)
		dateList, err := qs.Dates(r.Context(), options.DateField, "month")
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		items, err := qs.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if len(items) == 0 && !options.AllowEmpty {
			web.NotFound(w, r)
			return
		}
		renderDateView(w, r, options.Template, options.Context, templates.D{
			"year": year, "date_list": dateValues(dateList), "object_list": items,
		})
	}
}

// MonthArchiveViewOptions configures MonthArchiveView.
type MonthArchiveViewOptions[T any] struct {
	DateViewOptions[T]
}

// MonthArchiveView renders objects for a month and the days in that month.
func MonthArchiveView[T any](options MonthArchiveViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		year, month, ok := parseYearMonth(w, r)
		if !ok {
			return
		}
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		qs = qs.Filter(options.DateField+"__year", year).Filter(options.DateField+"__month", month)
		dateList, err := qs.Dates(r.Context(), options.DateField, "day")
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		items, err := qs.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if len(items) == 0 && !options.AllowEmpty {
			web.NotFound(w, r)
			return
		}
		renderDateView(w, r, options.Template, options.Context, templates.D{
			"year": year, "month": month, "date_list": dateValues(dateList), "object_list": items,
		})
	}
}

// DayArchiveViewOptions configures DayArchiveView.
type DayArchiveViewOptions[T any] struct {
	DateViewOptions[T]
}

// DayArchiveView renders objects for one day.
func DayArchiveView[T any](options DayArchiveViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		year, month, day, ok := parseYearMonthDay(w, r)
		if !ok {
			return
		}
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		qs = qs.Filter(options.DateField+"__year", year).
			Filter(options.DateField+"__month", month).
			Filter(options.DateField+"__day", day)
		items, err := qs.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if len(items) == 0 && !options.AllowEmpty {
			web.NotFound(w, r)
			return
		}
		renderDateView(w, r, options.Template, options.Context, templates.D{
			"year": year, "month": month, "day": day, "object_list": items,
		})
	}
}

// TodayArchiveViewOptions configures TodayArchiveView.
type TodayArchiveViewOptions[T any] struct {
	DateViewOptions[T]
}

// TodayArchiveView renders objects for the current date.
func TodayArchiveView[T any](options TodayArchiveViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		now := time.Now().UTC()
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		qs = qs.Filter(options.DateField+"__year", now.Year()).
			Filter(options.DateField+"__month", int(now.Month())).
			Filter(options.DateField+"__day", now.Day())
		items, err := qs.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if len(items) == 0 && !options.AllowEmpty {
			web.NotFound(w, r)
			return
		}
		renderDateView(w, r, options.Template, options.Context, templates.D{
			"year": now.Year(), "month": int(now.Month()), "day": now.Day(),
			"today": now, "object_list": items,
		})
	}
}

// DateDetailViewOptions configures DateDetailView.
type DateDetailViewOptions[T any] struct {
	Template    string
	Queryset    func(*web.Request) *orm.QuerySet[T]
	DateField   string
	LookupField string
	LookupParam string
	AllowFuture bool
	Context     func(*web.Request) templates.D
}

// DateDetailView fetches one object matching the URL date and lookup.
func DateDetailView[T any](options DateDetailViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		year, month, day, ok := parseYearMonthDay(w, r)
		if !ok {
			return
		}
		qs, ok := dateQueryset(w, r, options.Queryset, options.DateField, options.AllowFuture)
		if !ok {
			return
		}
		lookupField := options.LookupField
		if lookupField == "" {
			lookupField = "ID"
		}
		lookupParam := options.LookupParam
		if lookupParam == "" {
			lookupParam = "id"
		}
		lookup := r.Param(lookupParam)
		if lookup == "" {
			web.NotFound(w, r)
			return
		}
		qs = qs.Filter(options.DateField+"__year", year).
			Filter(options.DateField+"__month", month).
			Filter(options.DateField+"__day", day).
			Filter(lookupField, dateLookupValue[T](lookupField, lookup))
		item, err := qs.Get(r.Context())
		if !GetObjectOr404(w, r, err) {
			return
		}
		renderDateView(w, r, options.Template, options.Context, templates.D{
			"object": item, "year": year, "month": month, "day": day,
		})
	}
}

func dateQueryset[T any](w http.ResponseWriter, r *web.Request, build func(*web.Request) *orm.QuerySet[T], dateField string, allowFuture bool) (*orm.QuerySet[T], bool) {
	if build == nil || dateField == "" {
		web.ServerError(w, r, errNoQueryset)
		return nil, false
	}
	qs := build(r)
	if qs == nil {
		web.ServerError(w, r, errNoQueryset)
		return nil, false
	}
	if !allowFuture {
		qs = qs.Filter(dateField+"__lte", time.Now().UTC())
	}
	return qs, true
}

func renderDateView(w http.ResponseWriter, r *web.Request, template string, extra func(*web.Request) templates.D, data templates.D) {
	if extra != nil {
		for key, value := range extra(r) {
			data[key] = value
		}
	}
	Render(w, r, template, data)
}

func parseYear(w http.ResponseWriter, r *web.Request) (int, bool) {
	year, err := strconv.Atoi(r.Param("year"))
	if err != nil || year < 1 || year > 9999 {
		web.BadRequest(w, r, "Invalid year.")
		return 0, false
	}
	return year, true
}

func parseYearMonth(w http.ResponseWriter, r *web.Request) (int, int, bool) {
	year, ok := parseYear(w, r)
	if !ok {
		return 0, 0, false
	}
	month, err := strconv.Atoi(r.Param("month"))
	if err != nil || month < 1 || month > 12 {
		web.BadRequest(w, r, "Invalid month.")
		return 0, 0, false
	}
	return year, month, true
}

func parseYearMonthDay(w http.ResponseWriter, r *web.Request) (int, int, int, bool) {
	year, month, ok := parseYearMonth(w, r)
	if !ok {
		return 0, 0, 0, false
	}
	day, err := strconv.Atoi(r.Param("day"))
	if err != nil || day < 1 || day > 31 {
		web.BadRequest(w, r, "Invalid day.")
		return 0, 0, 0, false
	}
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if date.Day() != day || int(date.Month()) != month {
		web.BadRequest(w, r, "Invalid date.")
		return 0, 0, 0, false
	}
	return year, month, day, true
}

func dateLookupValue[T any](field, raw string) any {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return raw
	}
	for _, candidate := range schema.Fields {
		if !strings.EqualFold(candidate.Name, field) && !strings.EqualFold(candidate.Column, field) {
			continue
		}
		switch candidate.Type {
		case "IntegerField", "BigIntegerField", "SmallIntegerField", "AutoField", "BigAutoField", "PositiveIntegerField", "PositiveSmallIntegerField":
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
				return parsed
			}
		case "BooleanField":
			return raw == "1" || strings.EqualFold(raw, "true")
		}
		return raw
	}
	return raw
}
