package i18n

import "testing"

func FuzzPluralDecimal(f *testing.F) {
	f.Add("en", "1.0")
	f.Add("cs", "1.5")
	f.Add("ar", "0")
	f.Fuzz(func(t *testing.T, locale, value string) {
		_, _ = PluralCategoryDecimal(locale, value)
		_ = PluralCategoryFloat(locale, 1.5)
		_ = PluralCategoriesFloat(locale)
	})
}
