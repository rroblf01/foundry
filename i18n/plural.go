package i18n

import "strings"

// PluralCategory returns the CLDR plural category for an integer count in a
// locale. Unknown locales use the one/other rule.
func PluralCategory(locale string, n int) string {
	full := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	base := pluralBase(full)
	if base == "pt" && full == "pt-pt" {
		switch {
		case n == 1:
			return "one"
		case n != 0 && n%1000000 == 0:
			return "many"
		default:
			return "other"
		}
	}
	switch base {
	case "ar":
		switch {
		case n == 0:
			return "zero"
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case n%100 >= 3 && n%100 <= 10:
			return "few"
		case n%100 >= 11:
			return "many"
		default:
			return "other"
		}
	case "ru", "uk", "be", "sr", "hr", "bs":
		if n%10 == 1 && n%100 != 11 {
			return "one"
		}
		if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
			return "few"
		}
		return "many"
	case "pl":
		if n == 1 {
			return "one"
		}
		if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
			return "few"
		}
		return "many"
	case "cs", "sk":
		if n == 1 {
			return "one"
		}
		if n >= 2 && n <= 4 {
			return "few"
		}
		return "other"
	case "lt":
		if n%10 == 1 && n%100 != 11 {
			return "one"
		}
		if n%10 >= 2 && (n%100 < 10 || n%100 >= 20) {
			return "few"
		}
		return "other"
	case "lv":
		if n%10 == 0 || (n%100 >= 11 && n%100 <= 19) {
			return "zero"
		}
		if n%10 == 1 && n%100 != 11 {
			return "one"
		}
		return "other"
	case "he":
		switch n {
		case 1:
			return "one"
		case 2:
			return "two"
		default:
			return "other"
		}
	case "ro":
		if n == 1 {
			return "one"
		}
		if n == 0 || (n%100 >= 2 && n%100 <= 19) {
			return "few"
		}
		return "other"
	case "sl":
		switch n % 100 {
		case 1:
			return "one"
		case 2:
			return "two"
		case 3, 4:
			return "few"
		default:
			return "other"
		}
	case "ga":
		switch {
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case n >= 3 && n <= 6:
			return "few"
		case n >= 7 && n <= 10:
			return "many"
		default:
			return "other"
		}
	case "gd":
		switch {
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case n >= 3 && n <= 10:
			return "few"
		default:
			return "other"
		}
	case "cy", "kw":
		switch n {
		case 0:
			return "zero"
		case 1:
			return "one"
		case 2:
			return "two"
		case 3:
			return "few"
		case 6:
			return "many"
		default:
			return "other"
		}
	case "gv":
		switch {
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case n >= 3 && n <= 10:
			return "few"
		default:
			return "other"
		}
	case "br":
		switch {
		case n == 1:
			return "one"
		case n == 2:
			return "two"
		case n == 3 || n == 4 || n == 9:
			return "few"
		case n == 1000000:
			return "many"
		default:
			return "other"
		}
	case "mk", "is":
		if n%10 == 1 && n%100 != 11 {
			return "one"
		}
		return "other"
	case "mt":
		if n == 1 {
			return "one"
		}
		if n == 0 || (n%100 >= 2 && n%100 <= 10) {
			return "few"
		}
		if n%100 >= 11 && n%100 <= 19 {
			return "many"
		}
		return "other"
	case "fr":
		switch {
		case n == 0 || n == 1:
			return "one"
		case n%1000000 == 0:
			return "many"
		default:
			return "other"
		}
	case "pt":
		switch {
		case n == 0 || n == 1:
			return "one"
		case n%1000000 == 0:
			return "many"
		default:
			return "other"
		}
	case "es", "it", "ca":
		switch {
		case n == 1:
			return "one"
		case n != 0 && n%1000000 == 0:
			return "many"
		default:
			return "other"
		}
	case "fil":
		if n == 1 || n == 2 || n == 3 {
			return "one"
		}
		switch n % 10 {
		case 4, 6, 9:
			return "other"
		default:
			return "one"
		}
	case "hi", "bn", "gu", "pa", "am", "si", "ti", "ak", "as", "fa", "kn", "mr", "vi", "zu", "hy":
		if n == 0 || n == 1 {
			return "one"
		}
		return "other"
	case "ur", "ta", "te", "ml", "sw", "az", "kk", "ky", "uz", "ne", "ka",
		"so", "ha", "xh", "st", "tn", "ny", "rw", "om", "sn", "lg", "ee":
		if n == 1 {
			return "one"
		}
		return "other"
	case "ja", "zh", "ko", "th", "id", "ms", "km", "lo", "my", "yo", "ig":
		return "other"
	case "gl", "eu", "tr":
		if n == 1 {
			return "one"
		}
		return "other"
	default:
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

var pluralOrders = map[string][]string{
	"ar": {"zero", "one", "two", "few", "many", "other"},
	"ru": {"one", "few", "many", "other"},
	"uk": {"one", "few", "many", "other"},
	"be": {"one", "few", "many", "other"},
	"sr": {"one", "few", "many", "other"},
	"hr": {"one", "few", "many", "other"},
	"bs": {"one", "few", "many", "other"},
	"pl": {"one", "few", "many", "other"},
	"cs": {"one", "few", "other"},
	"sk": {"one", "few", "other"},
	"lt": {"one", "few", "other"},
	"lv": {"zero", "one", "other"},
	"he": {"one", "two", "other"},
	"ro": {"one", "few", "other"},
	"sl": {"one", "two", "few", "other"},
	"ga": {"one", "two", "few", "many", "other"},
	"gd": {"one", "two", "few", "other"},
	"cy": {"zero", "one", "two", "few", "many", "other"},
	"kw": {"zero", "one", "two", "few", "many", "other"},
	"gv": {"one", "two", "few", "other"},
	"br": {"one", "two", "few", "many", "other"},
	"mt": {"one", "few", "many", "other"},
	"fr": {"one", "many", "other"},
	"pt": {"one", "many", "other"},
	"es": {"one", "many", "other"},
	"it": {"one", "many", "other"},
	"ca": {"one", "many", "other"},
	"ja": {"other"},
	"zh": {"other"},
	"ko": {"other"},
	"vi": {"other"},
	"th": {"other"},
	"id": {"other"},
	"ms": {"other"},
	"km": {"other"},
	"lo": {"other"},
	"my": {"other"},
	"yo": {"other"},
	"ig": {"other"},
}

// PluralCategories returns the gettext plural-form order for locale.
func PluralCategories(locale string) []string {
	base := pluralBase(locale)
	if order, ok := pluralOrders[base]; ok {
		return append([]string(nil), order...)
	}
	return []string{"one", "other"}
}

func pluralIndex(locale string, n int) int {
	category := PluralCategory(locale, n)
	for index, candidate := range PluralCategories(locale) {
		if candidate == category {
			return index
		}
	}
	return 0
}

func pluralBase(locale string) string {
	locale = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if index := strings.IndexByte(locale, '-'); index > 0 {
		locale = locale[:index]
	}
	return locale
}
