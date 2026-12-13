package formats

// Currency data for the hand-curated locales. Generated locales carry their
// own CLDR currency data in zz_locales_cldr.go.
func init() {
	type currency struct {
		symbol   string
		code     string
		before   bool
		decimals int
	}
	curated := map[string]currency{
		"en":    {"$", "USD", true, 2},
		"en-gb": {"£", "GBP", true, 2},
		"es":    {"€", "EUR", false, 2},
		"fr":    {"€", "EUR", false, 2},
		"de":    {"€", "EUR", false, 2},
		"it":    {"€", "EUR", false, 2},
		"pt":    {"€", "EUR", false, 2},
		"pt-br": {"R$", "BRL", true, 2},
		"ja":    {"￥", "JPY", true, 0},
		"zh":    {"¥", "CNY", true, 2},
		"hi":    {"₹", "INR", true, 2},
		"ru":    {"₽", "RUB", false, 2},
		"ko":    {"₩", "KRW", true, 0},
		"ar":    {"ج.م.", "EGP", true, 2},
		"tr":    {"₺", "TRY", true, 2},
		"pl":    {"zł", "PLN", false, 2},
		"sv":    {"kr", "SEK", false, 2},
		"nl":    {"€", "EUR", true, 2},
	}
	for locale, data := range curated {
		format, ok := locales[locale]
		if !ok {
			continue
		}
		format.Currency = data.symbol
		format.CurrencyCode = data.code
		format.CurrencyBefore = data.before
		format.CurrencyDecimals = data.decimals
		locales[locale] = format
	}
}
