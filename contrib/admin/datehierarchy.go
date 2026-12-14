package admin

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v2/formats"
	"github.com/rroblf01/foundry/v2/web"
)

// DateHierarchy is the year/month/day navigation state of a changelist.
type DateHierarchy struct {
	Field  string
	Year   int
	Month  int
	Day    int
	Years  []int
	Months []int
	Days   []int
}

func hierarchyDate(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		return parseHierarchyDate(typed)
	case []byte:
		return parseHierarchyDate(string(typed))
	}
	return time.Time{}, false
}

func parseHierarchyDate(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if stamp, err := time.Parse(layout, value); err == nil {
			return stamp, true
		}
	}
	return time.Time{}, false
}

func sortedKeys(values map[int]bool) []int {
	out := make([]int, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}

func hierarchyParams(field string) (string, string, string) {
	return field + "__year", field + "__month", field + "__day"
}

func parseHierarchyValues(query url.Values, field string) (int, int, int, error) {
	if field == "" {
		return 0, 0, 0, nil
	}
	yearKey, monthKey, dayKey := hierarchyParams(field)
	year, err := parseHierarchyPart(query.Get(yearKey), "year", 1, 9999)
	if err != nil {
		return 0, 0, 0, err
	}
	month, err := parseHierarchyPart(query.Get(monthKey), "month", 1, 12)
	if err != nil {
		return 0, 0, 0, err
	}
	day, err := parseHierarchyPart(query.Get(dayKey), "day", 1, 31)
	if err != nil {
		return 0, 0, 0, err
	}
	if month > 0 && year == 0 {
		return 0, 0, 0, fmt.Errorf("admin: month filter needs a year")
	}
	if day > 0 && month == 0 {
		return 0, 0, 0, fmt.Errorf("admin: day filter needs a month")
	}
	if day > 0 {
		stamp := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if stamp.Day() != day || int(stamp.Month()) != month {
			return 0, 0, 0, fmt.Errorf("admin: invalid day %d for %04d-%02d", day, year, month)
		}
	}
	return year, month, day, nil
}

func parseHierarchyPart(raw, name string, min, max int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < min || value > max {
		return 0, fmt.Errorf("admin: invalid %s %q", name, raw)
	}
	return value, nil
}

// renderDateHierarchy builds the year/month/day navigation links, preserving
// search, filters and ordering.
func renderDateHierarchy(r *web.Request, hierarchy *DateHierarchy) string {
	if hierarchy == nil || len(hierarchy.Years) == 0 {
		return ""
	}
	query := copyValues(r.URL.Query())
	yearKey, monthKey, dayKey := hierarchyParams(hierarchy.Field)
	query.Del("p")
	query.Del(yearKey)
	query.Del(monthKey)
	query.Del(dayKey)
	clearDate := copyValues(query)

	var builder strings.Builder
	builder.WriteString(`<nav class="date-hierarchy">`)
	if hierarchy.Year == 0 {
		for index, year := range hierarchy.Years {
			if index > 0 {
				builder.WriteString(" ")
			}
			fmt.Fprintf(&builder, `<a href="?%s">%d</a>`, dateLink(query, yearKey, year), year)
		}
		builder.WriteString(`</nav>`)
		return builder.String()
	}
	fmt.Fprintf(&builder, `<a href="?%s">All years</a> `, clearDate.Encode())
	selectedYear := copyValues(query)
	selectedYear.Set(yearKey, strconv.Itoa(hierarchy.Year))
	for index, year := range hierarchy.Years {
		if index > 0 {
			builder.WriteString(" ")
		}
		if year == hierarchy.Year {
			builder.WriteString(`<strong>` + strconv.Itoa(year) + `</strong>`)
			continue
		}
		link := copyValues(query)
		link.Set(yearKey, strconv.Itoa(year))
		fmt.Fprintf(&builder, `<a href="?%s">%d</a>`, link.Encode(), year)
	}
	if len(hierarchy.Months) > 0 {
		builder.WriteString(` / `)
		months := formats.ForLocale(formats.DefaultLocale()).Months
		for index, month := range hierarchy.Months {
			if index > 0 {
				builder.WriteString(" ")
			}
			if month == hierarchy.Month {
				builder.WriteString(`<strong>` + monthName(months, month) + `</strong>`)
				continue
			}
			link := copyValues(selectedYear)
			link.Set(monthKey, strconv.Itoa(month))
			fmt.Fprintf(&builder, `<a href="?%s">%s</a>`, link.Encode(), monthName(months, month))
		}
	}
	if hierarchy.Month > 0 && len(hierarchy.Days) > 0 {
		builder.WriteString(` / `)
		monthLink := copyValues(selectedYear)
		monthLink.Set(monthKey, strconv.Itoa(hierarchy.Month))
		for index, day := range hierarchy.Days {
			if index > 0 {
				builder.WriteString(" ")
			}
			if day == hierarchy.Day {
				builder.WriteString(`<strong>` + strconv.Itoa(day) + `</strong>`)
				continue
			}
			link := copyValues(monthLink)
			link.Set(dayKey, strconv.Itoa(day))
			fmt.Fprintf(&builder, `<a href="?%s">%d</a>`, link.Encode(), day)
		}
	}
	builder.WriteString(`</nav>`)
	return builder.String()
}

func dateLink(query url.Values, key string, value int) string {
	next := copyValues(query)
	next.Set(key, strconv.Itoa(value))
	return next.Encode()
}

func monthName(months []string, month int) string {
	if month >= 1 && month <= len(months) {
		return months[month-1]
	}
	return strconv.Itoa(month)
}
