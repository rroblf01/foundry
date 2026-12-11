package i18n

import "strings"

// pluralIndex returns the plural form index for a locale and count. It covers
// the common one/two/few/many families used by gettext catalogs.
func pluralIndex(locale string, n int) int {
	locale = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if index := strings.IndexByte(locale, '-'); index > 0 {
		locale = locale[:index]
	}
	switch locale {
	case "ja", "zh", "ko", "th", "vi", "id", "tr", "fa":
		return 0
	case "fr", "pt":
		if n == 0 || n == 1 {
			return 0
		}
		return 1
	case "ru", "uk", "be", "sr", "hr", "bs":
		if n%10 == 1 && n%100 != 11 {
			return 0
		}
		if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
			return 1
		}
		return 2
	case "pl":
		if n == 1 {
			return 0
		}
		if n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14) {
			return 1
		}
		return 2
	case "cs", "sk":
		if n == 1 {
			return 0
		}
		if n >= 2 && n <= 4 {
			return 1
		}
		return 2
	case "ar":
		switch {
		case n == 0:
			return 0
		case n == 1:
			return 1
		case n == 2:
			return 2
		case n%100 >= 3 && n%100 <= 10:
			return 3
		case n%100 >= 11:
			return 4
		default:
			return 5
		}
	case "lv":
		if n%10 == 1 && n%100 != 11 {
			return 0
		}
		if n != 0 {
			return 1
		}
		return 2
	case "lt":
		if n%10 == 1 && n%100 != 11 {
			return 0
		}
		if n%10 >= 2 && (n%100 < 10 || n%100 >= 20) {
			return 1
		}
		return 2
	default:
		if n == 1 {
			return 0
		}
		return 1
	}
}
