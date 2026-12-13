// Package formats implements Django-style localized date, time and number
// formatting for the built-in locales.
package formats

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/conf"
	"github.com/rroblf01/foundry/timezone"
)

// Format describes the localized formats of one locale.
type Format struct {
	Date                    string
	Time                    string
	DateTime                string
	ShortDate               string
	ShortDateTime           string
	FirstDayOfWeek          int
	Decimal                 string
	Thousand                string
	NumberGrouping          int
	NumberGroupingSecondary int
	Currency                string
	CurrencyCode            string
	CurrencyBefore          bool
	CurrencyDecimals        int
	Months                  []string
	MonthsShort             []string
	Weekdays                []string
	WeekdaysShort           []string
	AM                      string
	PM                      string
	Midnight                string
	Noon                    string
}

var locales = map[string]Format{
	"en": {
		Date: "N j, Y", Time: "P", DateTime: "N j, Y, P",
		ShortDate: "m/d/Y", ShortDateTime: "m/d/Y P", FirstDayOfWeek: 0,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		Weekdays:      []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		WeekdaysShort: []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
		AM:            "a.m.", PM: "p.m.", Midnight: "midnight", Noon: "noon",
	},
	"en-gb": {
		Date: "j F Y", Time: "H:i", DateTime: "j F Y, H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ".", Thousand: ",", NumberGrouping: 3,
		Months:        []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		MonthsShort:   []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		Weekdays:      []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		WeekdaysShort: []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
		AM:            "am", PM: "pm", Midnight: "midnight", Noon: "noon",
	},
	"es": {
		Date: "j \\d\\e F \\d\\e Y", Time: "H:i", DateTime: "j \\d\\e F \\d\\e Y \\a \\l\\a\\s H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"},
		MonthsShort:   []string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"},
		Weekdays:      []string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"},
		WeekdaysShort: []string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"},
		AM:            "a. m.", PM: "p. m.", Midnight: "medianoche", Noon: "mediodía",
	},
	"fr": {
		Date: "j F Y", Time: "H:i", DateTime: "j F Y à H:i",
		ShortDate: "d/m/Y", ShortDateTime: "d/m/Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: " ", NumberGrouping: 3,
		Months:        []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
		MonthsShort:   []string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."},
		Weekdays:      []string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"},
		WeekdaysShort: []string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."},
		AM:            "AM", PM: "PM", Midnight: "minuit", Noon: "midi",
	},
	"de": {
		Date: "j. F Y", Time: "H:i", DateTime: "j. F Y H:i",
		ShortDate: "d.m.Y", ShortDateTime: "d.m.Y H:i", FirstDayOfWeek: 1,
		Decimal: ",", Thousand: ".", NumberGrouping: 3,
		Months:        []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
		MonthsShort:   []string{"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez."},
		Weekdays:      []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"},
		WeekdaysShort: []string{"So.", "Mo.", "Di.", "Mi.", "Do.", "Fr.", "Sa."},
		AM:            "AM", PM: "PM", Midnight: "Mitternacht", Noon: "Mittag",
	},
}

// ForLocale returns the format data for locale, falling back to its base
// language and then to en-us.
func ForLocale(locale string) Format {
	locale = normalize(locale)
	if format, ok := locales[locale]; ok {
		return format
	}
	if index := strings.IndexAny(locale, "-_"); index > 0 {
		if format, ok := locales[locale[:index]]; ok {
			return format
		}
	}
	if locale == "en-us" {
		return locales["en"]
	}
	return locales["en"]
}

// RegisterLocale installs or replaces localized format data for a locale.
// It is intended for startup configuration and for supplying CLDR data beyond
// the built-in set.
func RegisterLocale(locale string, format Format) {
	locale = strings.ToLower(strings.TrimSpace(locale))
	locale = strings.ReplaceAll(locale, "_", "-")
	if locale == "" {
		return
	}
	locales[locale] = format
}

// UnregisterLocale removes a locale and reports whether it existed.
func UnregisterLocale(locale string) bool {
	locale = strings.ToLower(strings.TrimSpace(locale))
	locale = strings.ReplaceAll(locale, "_", "-")
	if _, ok := locales[locale]; !ok {
		return false
	}
	delete(locales, locale)
	return true
}

// DefaultLocale returns the configured LANGUAGE_CODE or en-us.
func DefaultLocale() string {
	if settings, ok := conf.Lookup(); ok && settings.LanguageCode != "" {
		return settings.LanguageCode
	}
	return "en-us"
}

// DateFormat formats value using a Django date pattern. An empty pattern uses
// the locale's DATE_FORMAT. Values are converted with TemplateLocaltime.
func DateFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), choose(pattern, ForLocale(locale).Date), locale)
}

// TimeFormat formats value using a Django time pattern. An empty pattern uses
// the locale's TIME_FORMAT.
func TimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), choose(pattern, ForLocale(locale).Time), locale)
}

// DateTimeFormat formats value using a Django date/time pattern.
func DateTimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), choose(pattern, ForLocale(locale).DateTime), locale)
}

// ShortDateFormat formats value using the locale's SHORT_DATE_FORMAT.
func ShortDateFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), choose(pattern, ForLocale(locale).ShortDate), locale)
}

// ShortDateTimeFormat formats value using SHORT_DATETIME_FORMAT.
func ShortDateTimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), choose(pattern, ForLocale(locale).ShortDateTime), locale)
}

// NumberFormat formats a number with the locale's decimal and thousand
// separators. decimalPlaces < 0 keeps the shortest representation.
func NumberFormat(value float64, decimalPlaces int, useGrouping bool, locale string) string {
	format := ForLocale(locale)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	text := strconv.FormatFloat(value, 'f', decimalPlaces, 64)
	negative := strings.HasPrefix(text, "-")
	if negative {
		text = text[1:]
	}
	integer, fraction := text, ""
	if index := strings.IndexByte(text, '.'); index >= 0 {
		integer, fraction = text[:index], text[index+1:]
	}
	if useGrouping && format.NumberGrouping > 0 && len(integer) > format.NumberGrouping {
		primary := format.NumberGrouping
		secondary := format.NumberGroupingSecondary
		if secondary <= 0 {
			secondary = primary
		}
		groups := []string{integer[len(integer)-primary:]}
		integer = integer[:len(integer)-primary]
		for len(integer) > secondary {
			groups = append([]string{integer[len(integer)-secondary:]}, groups...)
			integer = integer[:len(integer)-secondary]
		}
		groups = append([]string{integer}, groups...)
		integer = strings.Join(groups, format.Thousand)
	}
	out := integer
	if fraction != "" {
		out += format.Decimal + fraction
	}
	if negative {
		out = "-" + out
	}
	return out
}

// CurrencyFormat formats value using the locale's default currency symbol and
// decimal precision.
func CurrencyFormat(value float64, locale string) string {
	format := ForLocale(locale)
	amount := NumberFormat(value, format.CurrencyDecimals, true, locale)
	symbol := format.Currency
	if symbol == "" {
		symbol = format.CurrencyCode
	}
	if symbol == "" {
		return amount
	}
	if format.CurrencyBefore {
		return symbol + amount
	}
	return amount + " " + symbol
}

// DjangoLayout converts a Django pattern to a Go time layout. It covers the
// common numeric and name tokens; use the Format functions for full
// localization.
func DjangoLayout(pattern string) string {
	replacements := map[rune]string{
		'Y': "2006", 'y': "06",
		'm': "01", 'n': "1",
		'd': "02", 'j': "2",
		'H': "15", 'G': "15",
		'h': "03", 'g': "3",
		'i': "04", 's': "05",
		'M': "Jan", 'F': "January", 'b': "jan",
		'D': "Mon", 'l': "Monday",
		'a': "pm", 'A': "PM",
		'T': "MST", 'O': "-0700", 'Z': "-07:00",
		'U': "", 'P': "3:04 pm",
	}
	var builder strings.Builder
	escaped := false
	for _, r := range pattern {
		if escaped {
			builder.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if replacement, ok := replacements[r]; ok {
			builder.WriteString(replacement)
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func choose(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func normalize(locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	locale = strings.ReplaceAll(locale, "_", "-")
	if locale == "" {
		return normalize(DefaultLocale())
	}
	return locale
}

func formatTime(value time.Time, pattern, locale string) string {
	format := ForLocale(locale)
	var builder strings.Builder
	escaped := false
	for _, token := range pattern {
		if escaped {
			builder.WriteRune(token)
			escaped = false
			continue
		}
		if token == '\\' {
			escaped = true
			continue
		}
		switch token {
		case 'Y':
			builder.WriteString(fmt.Sprintf("%04d", value.Year()))
		case 'y':
			builder.WriteString(fmt.Sprintf("%02d", value.Year()%100))
		case 'm':
			builder.WriteString(fmt.Sprintf("%02d", int(value.Month())))
		case 'n':
			builder.WriteString(strconv.Itoa(int(value.Month())))
		case 'F':
			builder.WriteString(format.Months[int(value.Month())-1])
		case 'M':
			builder.WriteString(format.MonthsShort[int(value.Month())-1])
		case 'b':
			builder.WriteString(strings.ToLower(format.MonthsShort[int(value.Month())-1]))
		case 'E':
			builder.WriteString(format.Months[int(value.Month())-1])
		case 'd':
			builder.WriteString(fmt.Sprintf("%02d", value.Day()))
		case 'j':
			builder.WriteString(strconv.Itoa(value.Day()))
		case 'D':
			builder.WriteString(format.WeekdaysShort[int(value.Weekday())])
		case 'l':
			builder.WriteString(format.Weekdays[int(value.Weekday())])
		case 'w':
			builder.WriteString(strconv.Itoa(int(value.Weekday())))
		case 'N':
			builder.WriteString(format.MonthsShort[int(value.Month())-1] + ".")
		case 'S':
			builder.WriteString(ordinal(value.Day()))
		case 'W':
			_, week := value.ISOWeek()
			builder.WriteString(fmt.Sprintf("%02d", week))
		case 'z':
			builder.WriteString(strconv.Itoa(value.YearDay() - 1))
		case 't':
			builder.WriteString(strconv.Itoa(daysInMonth(value)))
		case 'L':
			if isLeap(value.Year()) {
				builder.WriteString("True")
			} else {
				builder.WriteString("False")
			}
		case 'H':
			builder.WriteString(fmt.Sprintf("%02d", value.Hour()))
		case 'G':
			builder.WriteString(strconv.Itoa(value.Hour()))
		case 'h':
			builder.WriteString(fmt.Sprintf("%02d", hour12(value.Hour())))
		case 'g':
			builder.WriteString(strconv.Itoa(hour12(value.Hour())))
		case 'i':
			builder.WriteString(fmt.Sprintf("%02d", value.Minute()))
		case 's':
			builder.WriteString(fmt.Sprintf("%02d", value.Second()))
		case 'u':
			builder.WriteString(fmt.Sprintf("%06d", value.Nanosecond()/1000))
		case 'a':
			if value.Hour() < 12 {
				builder.WriteString(format.AM)
			} else {
				builder.WriteString(format.PM)
			}
		case 'A':
			if value.Hour() < 12 {
				builder.WriteString(strings.ToUpper(format.AM))
			} else {
				builder.WriteString(strings.ToUpper(format.PM))
			}
		case 'P':
			if value.Hour() == 0 && value.Minute() == 0 {
				builder.WriteString(format.Midnight)
			} else if value.Hour() == 12 && value.Minute() == 0 {
				builder.WriteString(format.Noon)
			} else {
				builder.WriteString(strconv.Itoa(hour12(value.Hour())))
				builder.WriteString(":")
				builder.WriteString(fmt.Sprintf("%02d", value.Minute()))
				builder.WriteString(" ")
				if value.Hour() < 12 {
					builder.WriteString(format.AM)
				} else {
					builder.WriteString(format.PM)
				}
			}
		case 'e':
			builder.WriteString(value.Location().String())
		case 'O':
			builder.WriteString(value.Format("-0700"))
		case 'T':
			builder.WriteString(value.Format("MST"))
		case 'Z':
			_, offset := value.Zone()
			builder.WriteString(strconv.Itoa(offset))
		case 'U':
			builder.WriteString(strconv.FormatInt(value.Unix(), 10))
		case 'c':
			builder.WriteString(value.Format("2006-01-02T15:04:05-07:00"))
		case 'r':
			builder.WriteString(value.Format("Mon, 02 Jan 2006 15:04:05 -0700"))
		default:
			builder.WriteRune(token)
		}
	}
	return builder.String()
}

func hour12(hour int) int {
	hour %= 12
	if hour == 0 {
		return 12
	}
	return hour
}

func daysInMonth(value time.Time) int {
	return time.Date(value.Year(), value.Month()+1, 0, 0, 0, 0, 0, value.Location()).Day()
}

func isLeap(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

func ordinal(day int) string {
	if day%100 >= 11 && day%100 <= 13 {
		return "th"
	}
	switch day % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}
