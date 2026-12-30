// Package humanize adds Django's humanize template filters to a Foundry
// template engine.
package humanize

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/templates"
)

// Register installs intcomma, intword, ordinal, apnumber, naturaltime and
// naturalday on engine.
func Register(engine *templates.Engine) {
	if engine == nil {
		return
	}
	// Lets templates say {% load humanize %}, as in Django.
	engine.RegisterLibrary("humanize", templates.Library{})
	engine.RegisterFilter("intcomma", intcomma)
	engine.RegisterFilter("intword", intword)
	engine.RegisterFilter("ordinal", ordinal)
	engine.RegisterFilter("apnumber", apnumber)
	engine.RegisterFilter("naturaltime", naturaltime)
	engine.RegisterFilter("naturalday", naturalday)
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func intcomma(value any, _ []any) (any, error) {
	number, ok := numberValue(value)
	if !ok {
		return value, nil
	}
	negative := number < 0
	number = math.Abs(number)
	whole := int64(math.Trunc(number))
	fraction := number - float64(whole)
	text := strconv.FormatInt(whole, 10)
	parts := []string{}
	for len(text) > 3 {
		parts = append([]string{text[len(text)-3:]}, parts...)
		text = text[:len(text)-3]
	}
	parts = append([]string{text}, parts...)
	out := strings.Join(parts, ",")
	if fraction > 0 {
		out += strings.TrimPrefix(strconv.FormatFloat(fraction, 'f', 2, 64), "0")
		out = strings.TrimRight(out, "0")
	}
	if negative {
		out = "-" + out
	}
	return out, nil
}

func intword(value any, _ []any) (any, error) {
	number, ok := numberValue(value)
	if !ok {
		return value, nil
	}
	units := []string{"", "thousand", "million", "billion", "trillion", "quadrillion"}
	index := 0
	absolute := math.Abs(number)
	for absolute >= 1000 && index < len(units)-1 {
		absolute /= 1000
		index++
	}
	if index == 0 {
		return fmt.Sprintf("%.0f", number), nil
	}
	sign := ""
	if number < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s%.1f %s", sign, absolute, units[index]), nil
}

func ordinal(value any, _ []any) (any, error) {
	number, ok := numberValue(value)
	if !ok {
		return value, nil
	}
	n := int64(number)
	absolute := n
	if absolute < 0 {
		absolute = -absolute
	}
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
	return fmt.Sprintf("%d%s", n, suffix), nil
}

var apNumbers = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}

func apnumber(value any, _ []any) (any, error) {
	number, ok := numberValue(value)
	if !ok {
		return value, nil
	}
	n := int(number)
	if n >= 0 && n <= 9 {
		return apNumbers[n], nil
	}
	return fmt.Sprintf("%d", n), nil
}

func asTime(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, typed); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

func naturaltime(value any, _ []any) (any, error) {
	stamp, ok := asTime(value)
	if !ok {
		return value, nil
	}
	delta := time.Since(stamp)
	if delta < 0 {
		delta = -delta
	}
	seconds := int64(math.Round(delta.Seconds()))
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d seconds", seconds), nil
	case seconds < 3600:
		minutes := seconds / 60
		if minutes == 1 {
			return "a minute", nil
		}
		return fmt.Sprintf("%d minutes", minutes), nil
	case seconds < 86400:
		hours := seconds / 3600
		if hours == 1 {
			return "an hour", nil
		}
		return fmt.Sprintf("%d hours", hours), nil
	case seconds < 86400*30:
		days := seconds / 86400
		if days == 1 {
			return "a day", nil
		}
		return fmt.Sprintf("%d days", days), nil
	case seconds < 86400*365:
		months := seconds / (86400 * 30)
		if months == 1 {
			return "a month", nil
		}
		return fmt.Sprintf("%d months", months), nil
	default:
		years := seconds / (86400 * 365)
		if years == 1 {
			return "a year", nil
		}
		return fmt.Sprintf("%d years", years), nil
	}
}

func naturalday(value any, _ []any) (any, error) {
	stamp, ok := asTime(value)
	if !ok {
		return value, nil
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(stamp.Year(), stamp.Month(), stamp.Day(), 0, 0, 0, 0, stamp.Location())
	switch int(day.Sub(today).Hours() / 24) {
	case 0:
		return "today", nil
	case -1:
		return "yesterday", nil
	case 1:
		return "tomorrow", nil
	default:
		return stamp.Format("Jan 2, 2006"), nil
	}
}
