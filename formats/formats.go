// Package formats implements Django-style localized date, time and number
// formatting for the built-in locales.
package formats

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/timezone"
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
	// Digits maps ASCII digits to the locale numbering system. Empty means
	// Latin digits.
	Digits string
	// Exponential is the exponent marker (for example "E").
	Exponential string
	// PercentSymbol, placement and default precision.
	PercentSymbol   string
	PercentBefore   bool
	PercentSpace    bool
	PercentDecimals int
	// Compact maps a power-of-ten scale to its short suffix (for example
	// 1000 -> "K").
	Compact       map[int64]string
	Months        []string
	MonthsShort   []string
	Weekdays      []string
	WeekdaysShort []string
	AM            string
	PM            string
	Midnight      string
	Noon          string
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
	return formatTime(timezone.TemplateLocaltime(value), namedFormat(choose(pattern, ForLocale(locale).Date), locale), locale)
}

// TimeFormat formats value using a Django time pattern. An empty pattern uses
// the locale's TIME_FORMAT.
func TimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), namedFormat(choose(pattern, ForLocale(locale).Time), locale), locale)
}

// FormatValue formats value as given, without converting its time zone. The
// pattern may also name a format setting such as "DATETIME_FORMAT".
func FormatValue(value time.Time, pattern, locale string) string {
	return formatTime(value, namedFormat(pattern, locale), locale)
}

// DateTimeFormat formats value using a Django date/time pattern.
func DateTimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), namedFormat(choose(pattern, ForLocale(locale).DateTime), locale), locale)
}

// ShortDateFormat formats value using the locale's SHORT_DATE_FORMAT.
func ShortDateFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), namedFormat(choose(pattern, ForLocale(locale).ShortDate), locale), locale)
}

// ShortDateTimeFormat formats value using SHORT_DATETIME_FORMAT.
func ShortDateTimeFormat(value time.Time, pattern, locale string) string {
	return formatTime(timezone.TemplateLocaltime(value), namedFormat(choose(pattern, ForLocale(locale).ShortDateTime), locale), locale)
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
	return localizeDigits(out, format)
}

func localizeDigits(text string, format Format) string {
	if format.Digits == "" {
		return text
	}
	digits := []rune(format.Digits)
	if len(digits) != 10 {
		return text
	}
	var builder strings.Builder
	for _, r := range text {
		if r >= '0' && r <= '9' {
			builder.WriteRune(digits[r-'0'])
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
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

// PercentFormat renders value as a percentage using the locale pattern.
// decimalPlaces < 0 uses the locale default.
func PercentFormat(value float64, decimalPlaces int, locale string) string {
	format := ForLocale(locale)
	if decimalPlaces < 0 {
		decimalPlaces = format.PercentDecimals
	}
	amount := NumberFormat(value*100, decimalPlaces, true, locale)
	symbol := format.PercentSymbol
	if symbol == "" {
		symbol = "%"
	}
	separator := ""
	if format.PercentSpace {
		separator = " "
	}
	if format.PercentBefore {
		return symbol + separator + amount
	}
	return amount + separator + symbol
}

// ScientificFormat renders value in scientific notation using the locale's
// decimal separator, exponent marker and digits.
func ScientificFormat(value float64, decimalPlaces int, locale string) string {
	format := ForLocale(locale)
	if decimalPlaces < 0 {
		decimalPlaces = 0
	}
	negative := value < 0
	text := strconv.FormatFloat(math.Abs(value), 'e', decimalPlaces, 64)
	parts := strings.SplitN(text, "e", 2)
	mantissa := parts[0]
	exponent := ""
	if len(parts) == 2 {
		exponent = parts[1]
	}
	mantissa = strings.Replace(mantissa, ".", format.Decimal, 1)
	marker := format.Exponential
	if marker == "" {
		marker = "E"
	}
	sign := ""
	if strings.HasPrefix(exponent, "+") {
		exponent = exponent[1:]
		sign = "+"
	} else if strings.HasPrefix(exponent, "-") {
		exponent = exponent[1:]
		sign = "-"
	}
	exponent = strings.TrimLeft(exponent, "0")
	if exponent == "" {
		exponent = "0"
	}
	out := mantissa + marker + sign + exponent
	if negative {
		out = "-" + out
	}
	return localizeDigits(out, format)
}

// CompactFormat renders value with the locale's short scale suffix.
func CompactFormat(value float64, decimalPlaces int, locale string) string {
	format := ForLocale(locale)
	absolute := math.Abs(value)
	var scale int64
	for candidate := range format.Compact {
		if candidate > scale && absolute >= float64(candidate) {
			scale = candidate
		}
	}
	if scale == 0 {
		return NumberFormat(value, decimalPlaces, true, locale)
	}
	pattern := format.Compact[scale]
	zeros := 0
	for zeros < len(pattern) && pattern[zeros] == '0' {
		zeros++
	}
	if zeros == 0 {
		return NumberFormat(value, decimalPlaces, true, locale)
	}
	suffix := unquotePattern(pattern[zeros:])
	divisor := float64(scale) / math.Pow10(zeros-1)
	scaled := value / divisor
	if decimalPlaces < 0 {
		if math.Abs(scaled) < 10 {
			decimalPlaces = 1
		} else {
			decimalPlaces = 0
		}
	}
	body := NumberFormat(scaled, decimalPlaces, true, locale)
	body = strings.TrimSuffix(body, format.Decimal+"0")
	return body + suffix
}

func unquotePattern(pattern string) string {
	var builder strings.Builder
	quoted := false
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == '\'' {
			if quoted && i+1 < len(pattern) && pattern[i+1] == '\'' {
				builder.WriteByte('\'')
				i++
				continue
			}
			quoted = !quoted
			continue
		}
		builder.WriteByte(pattern[i])
	}
	return builder.String()
}

// Ordinal renders an integer ordinal using common CLDR suffix conventions.
func Ordinal(value int, locale string) string {
	format := ForLocale(locale)
	absolute := value
	if absolute < 0 {
		absolute = -absolute
	}
	number := NumberFormat(float64(absolute), 0, false, locale)
	base := strings.ToLower(strings.SplitN(normalize(locale), "-", 2)[0])
	switch base {
	case "en":
		suffix := "th"
		if absolute%100 < 11 || absolute%100 > 13 {
			switch absolute % 10 {
			case 1:
				suffix = "st"
			case 2:
				suffix = "nd"
			case 3:
				suffix = "rd"
			}
		}
		return number + suffix
	case "fr":
		if absolute == 1 {
			return number + "er"
		}
		return number + "e"
	case "es", "it", "pt":
		return number + "º"
	case "de", "nl", "sv", "da", "no", "nb", "nn", "fi":
		return number + "."
	default:
		if format.Digits != "" {
			return number + "."
		}
		return number + "th"
	}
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

// namedFormat resolves Django's format setting names, such as
// "SHORT_DATE_FORMAT", to the locale's pattern.
func namedFormat(pattern, locale string) string {
	switch pattern {
	case "DATE_FORMAT":
		return ForLocale(locale).Date
	case "TIME_FORMAT":
		return ForLocale(locale).Time
	case "DATETIME_FORMAT":
		return ForLocale(locale).DateTime
	case "SHORT_DATE_FORMAT":
		return ForLocale(locale).ShortDate
	case "SHORT_DATETIME_FORMAT":
		return ForLocale(locale).ShortDateTime
	case "YEAR_MONTH_FORMAT":
		return "F Y"
	case "MONTH_DAY_FORMAT":
		return "F j"
	}
	return pattern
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
