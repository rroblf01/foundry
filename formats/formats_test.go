package formats

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/timezone"
)

var sample = time.Date(2026, 12, 10, 8, 44, 5, 0, time.UTC)

func TestDateFormats(t *testing.T) {
	cases := []struct {
		locale  string
		pattern string
		want    string
	}{
		{"en-us", "Y-m-d", "2026-12-10"},
		{"en-us", "", "Dec. 10, 2026"},
		{"en", "N j, Y", "Dec. 10, 2026"},
		{"es", "", "10 de diciembre de 2026"},
		{"es-ES", "j \\d\\e F \\d\\e Y", "10 de diciembre de 2026"},
		{"fr", "j F Y", "10 décembre 2026"},
		{"de", "j. F Y", "10. Dezember 2026"},
		{"es", "D, j M y", "jue, 10 dic 26"},
		{"en-us", "l, F jS", "Thursday, December 10th"},
		{"en-us", "b W z t L", "dec 50 343 31 False"},
	}
	for _, test := range cases {
		if got := DateFormat(sample, test.pattern, test.locale); got != test.want {
			t.Errorf("DateFormat(%q, %q) = %q, want %q", test.locale, test.pattern, got, test.want)
		}
	}
	if got := ShortDateFormat(sample, "", "en-us"); got != "12/10/2026" {
		t.Errorf("ShortDateFormat = %q", got)
	}
	if got := ShortDateTimeFormat(sample, "", "de"); got != "10.12.2026 08:44" {
		t.Errorf("ShortDateTimeFormat = %q", got)
	}
}

func TestTimeFormats(t *testing.T) {
	cases := []struct {
		value   time.Time
		pattern string
		locale  string
		want    string
	}{
		{sample, "H:i:s", "en-us", "08:44:05"},
		{sample, "", "en-us", "8:44 a.m."},
		{sample, "g:i A", "es", "8:44 A. M."},
		{sample, "", "es", "08:44"},
		{time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), "P", "en-us", "midnight"},
		{time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), "P", "en-us", "noon"},
		{time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), "P", "es", "medianoche"},
		{sample, "c", "en-us", "2026-12-10T08:44:05+00:00"},
		{sample, "r", "en-us", "Thu, 10 Dec 2026 08:44:05 +0000"},
	}
	for _, test := range cases {
		if got := TimeFormat(test.value, test.pattern, test.locale); got != test.want {
			t.Errorf("TimeFormat(%q, %q) = %q, want %q", test.locale, test.pattern, got, test.want)
		}
	}
	if got := DateTimeFormat(sample, "", "en-us"); got != "Dec. 10, 2026, 8:44 a.m." {
		t.Errorf("DateTimeFormat = %q", got)
	}
}

func TestNumberFormat(t *testing.T) {
	cases := []struct {
		value    float64
		places   int
		grouping bool
		locale   string
		want     string
	}{
		{1234567.891, 2, true, "en-us", "1,234,567.89"},
		{1234567.891, 2, true, "es", "1.234.567,89"},
		{1234567.891, 2, true, "fr", "1 234 567,89"},
		{1234567.891, 2, true, "de", "1.234.567,89"},
		{1234.5, 2, false, "en-us", "1234.50"},
		{-1234.5, 1, true, "en-us", "-1,234.5"},
		{3, -1, true, "en-us", "3"},
	}
	for _, test := range cases {
		if got := NumberFormat(test.value, test.places, test.grouping, test.locale); got != test.want {
			t.Errorf("NumberFormat(%v, %v, %q) = %q, want %q", test.value, test.places, test.locale, got, test.want)
		}
	}
}

func TestFormatsUseActivatedTimezone(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	restore := timezone.Activate(madrid)
	defer restore()
	value := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	if got := DateFormat(value, "Y-m-d H:i", "en-us"); got != "2026-12-11 00:30" {
		t.Fatalf("timezone conversion = %q", got)
	}
	if got := DateFormat(value, "e O", "en-us"); !strings.Contains(got, "Madrid") || got == "" {
		t.Fatalf("zone output = %q", got)
	}
}

func TestDjangoLayout(t *testing.T) {
	layout := DjangoLayout(`Y-m-d \a\t H:i`)
	if got := sample.Format(layout); got != "2026-12-10 at 08:44" {
		t.Fatalf("layout = %q -> %q", layout, got)
	}
	if locale := ForLocale("pt-ZZ"); locale.Date != locales["pt"].Date {
		t.Fatalf("pt-BR = %+v", locale)
	}
	if locale := ForLocale("xx-YY"); locale.Date != locales["en"].Date {
		t.Fatalf("fallback = %+v", locale)
	}
	if locale := ForLocale("es-ZZ"); locale.Date != locales["es"].Date {
		t.Fatalf("base language = %+v", locale)
	}
}

func TestAdditionalLocaleFormats(t *testing.T) {
	cases := []struct {
		locale  string
		pattern string
		want    string
	}{
		{"it", "", "10 dicembre 2026"},
		{"pt", "", "10 de dezembro de 2026"},
		{"pt-BR", "", "10 de dezembro de 2026"},
		{"nl", "", "10 december 2026"},
		{"sv", "", "10 december 2026"},
		{"pl", "", "10 grudzień 2026"},
		{"ru", "", "10 декабрь 2026"},
		{"ja", "", "2026年12月10日"},
		{"zh", "", "2026年12月10日"},
		{"ko", "", "2026년 12월 10일"},
		{"ar", "", "10 ديسمبر 2026"},
		{"tr", "", "10 Aralık 2026"},
		{"hi", "", "10 दिसंबर 2026"},
		{"da", "", "10. december 2026"},
		{"fi", "", "10. joulukuu 2026"},
		{"cs", "", "10. prosinec 2026"},
		{"ro", "", "10 decembrie 2026"},
		{"el", "", "10 Δεκεμβρίου 2026"},
		{"he", "", "10 בדצמבר 2026"},
		{"id", "", "10 Desember 2026"},
		{"vi", "", "10 tháng 12 2026"},
		{"th", "", "10 ธันวาคม 2026"},
		{"uk", "", "10 грудень 2026"},
		{"bg", "", "10 декември 2026"},
		{"sk", "", "10. december 2026"},
		{"nb", "", "10. desember 2026"},
		{"no", "", "10. desember 2026"},
		{"ca", "", "10 desembre 2026"},
		{"gl", "", "10 de decembro de 2026"},
		{"eu", "", "2026 abendua 10"},
		{"af", "", "10 Desember 2026"},
		{"sq", "", "10 dhjetor 2026"},
		{"sr", "", "10. децембар 2026."},
		{"hr", "", "10. prosinac 2026."},
		{"et", "", "10. detsember 2026"},
		{"lt", "", "2026 gruodis 10"},
		{"lv", "", "10. decembris 2026"},
		{"sl", "", "10. december 2026"},
		{"ga", "", "10 Nollaig 2026"},
		{"cy", "", "10 Rhagfyr 2026"},
		{"br", "", "10 Kerzu 2026"},
		{"mt", "", "10 Diċembru 2026"},
		{"is", "", "10. desember 2026"},
		{"mk", "", "10 декември 2026"},
		{"be", "", "10 снежань 2026"},
		{"bn", "", "10 ডিসেম্বর 2026"},
		{"ur", "", "10 دسمبر 2026"},
		{"ta", "", "10 டிசம்பர் 2026"},
		{"te", "", "10 డిసెంబర్ 2026"},
		{"ml", "", "10 ഡിസംബർ 2026"},
		{"kn", "", "10 ಡಿಸೆಂಬರ್ 2026"},
		{"gu", "", "10 ડિસેમ્બર 2026"},
		{"mr", "", "10 डिसेंबर 2026"},
		{"pa", "", "10 ਦਸੰਬਰ 2026"},
		{"sw", "", "10 Desemba 2026"},
		{"ms", "", "10 Disember 2026"},
		{"fil", "", "10 Disyembre 2026"},
		{"am", "", "10 ዲሴምበር 2026"},
		{"az", "", "10 Dekabr 2026"},
		{"kk", "", "10 желтоқсан 2026"},
		{"ky", "", "10 декабрь 2026"},
		{"uz", "", "10 dekabr 2026"},
		{"ne", "", "10 डिसेम्बर 2026"},
		{"si", "", "10 දෙසැම්බර් 2026"},
		{"km", "", "10 ធ្នូ 2026"},
		{"lo", "", "10 ທັນວາ 2026"},
		{"my", "", "10 ဒီဇင်ဘာ 2026"},
		{"ka", "", "10 დეკემბერი 2026"},
		{"hy", "", "10 դեկտեմբեր 2026"},
		{"so", "", "10 Desembar 2026"},
		{"yo", "", "10 Ọ̀pẹ̀ 2026"},
		{"ig", "", "10 Disemba 2026"},
		{"ha", "", "10 Disamba 2026"},
		{"zu", "", "10 Disemba 2026"},
		{"xh", "", "10 Disemba 2026"},
		{"st", "", "10 Tshitwe 2026"},
		{"tn", "", "10 Sedimonthole 2026"},
		{"ny", "", "10 Disembala 2026"},
		{"rw", "", "10 Ukuboza 2026"},
		{"hu", "", "2026. december 10."},
		{"fa", "", "10 دسامبر 2026"},
		{"bs", "", "10. decembar 2026."},
		{"lb", "", "10. Dezember 2026"},
		{"eo", "", "10 decembro 2026"},
		{"fo", "", "10. desember 2026"},
		{"se", "", "10 juovlamánnu 2026"},
		{"gd", "", "10 An Dùbhlachd 2026"},
		{"la", "", "10 December 2026"},
		{"kw", "", "10 Kevardhu 2026"},
		{"gv", "", "10 Mee ny Nollick 2026"},
		{"ti", "", "10 ታሕሳስ 2026"},
		{"om", "", "10 Muddee 2026"},
		{"sn", "", "10 Zvita 2026"},
		{"lg", "", "10 Desemba 2026"},
		{"ak", "", "10 Ɔpɛnimma 2026"},
		{"ee", "", "10 Dzome 2026"},
	}
	for _, test := range cases {
		if got := DateFormat(sample, test.pattern, test.locale); got != test.want {
			t.Errorf("DateFormat(%q) = %q, want %q", test.locale, got, test.want)
		}
	}
	if got := NumberFormat(1234567.891, 2, true, "it"); got != "1.234.567,89" {
		t.Errorf("it number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "ru"); got != "1 234 567,89" {
		t.Errorf("ru number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "ar"); got != "1٬234٬567٫89" {
		t.Errorf("ar number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "uk"); got != "1 234 567,89" {
		t.Errorf("uk number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "ca"); got != "1.234.567,89" {
		t.Errorf("ca number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "lt"); got != "1 234 567,89" {
		t.Errorf("lt number = %q", got)
	}
	if got := NumberFormat(1234567.891, 2, true, "sl"); got != "1.234.567,89" {
		t.Errorf("sl number = %q", got)
	}
	locales := SupportedLocales()
	if len(locales) < 650 {
		t.Fatalf("supported locales = %d", len(locales))
	}
	for i := 1; i < len(locales); i++ {
		if locales[i-1] > locales[i] {
			t.Fatalf("locales not sorted: %v", locales)
		}
	}
	for _, locale := range []string{"it", "pt", "nl", "sv", "pl", "ru", "ja", "zh", "ar", "tr", "hi", "ko", "da", "fi", "cs", "ro", "el", "he", "id", "vi", "th", "uk", "bg", "sk", "nb", "no", "ca", "gl", "eu", "af", "sq", "sr", "hr", "et", "lt", "lv", "sl", "ga", "cy", "br", "mt", "is", "mk", "be", "bn", "ur", "ta", "te", "ml", "kn", "gu", "mr", "pa", "sw", "ms", "fil",
		"am", "az", "kk", "ky", "uz", "ne", "si", "km", "lo", "my", "ka", "hy",
		"so", "yo", "ig", "ha", "zu", "xh", "st", "tn", "ny", "rw",
		"hu", "fa", "bs", "lb", "eo", "fo", "se", "gd", "la",
		"kw", "gv", "ti", "om", "sn", "lg", "ak", "ee", "ps", "sd", "ckb", "mg", "mi", "sm", "to", "su", "jv", "ceb", "haw", "fy", "oc", "rm", "sc", "co", "ht", "wo", "ts", "as", "or", "sa", "kok"} {
		found := false
		for _, candidate := range locales {
			if candidate == locale {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("locale %q missing", locale)
		}
	}
}

func TestRegisterLocale(t *testing.T) {
	format := Format{Date: "Y-m-d", Time: "H:i", Decimal: ",", Thousand: "."}
	RegisterLocale("xx-test", format)
	defer UnregisterLocale("xx-test")
	if got := ForLocale("xx-test").Date; got != "Y-m-d" {
		t.Fatalf("registered date = %q", got)
	}
	if got := DateFormat(sample, "", "xx-test"); got != "2026-12-10" {
		t.Fatalf("registered format = %q", got)
	}
	found := false
	for _, locale := range SupportedLocales() {
		if locale == "xx-test" {
			found = true
		}
	}
	if !found {
		t.Fatal("registered locale missing from SupportedLocales")
	}
	if !UnregisterLocale("xx-test") {
		t.Fatal("unregister reported missing locale")
	}
	if UnregisterLocale("xx-test") {
		t.Fatal("second unregister succeeded")
	}
}

func TestCLDRLocaleIntegrity(t *testing.T) {
	locales := SupportedLocales()
	if len(locales) < 650 {
		t.Fatalf("supported locales = %d, want the full CLDR catalog", len(locales))
	}
	for _, locale := range locales {
		format := locales_ForTest(locale)
		if format.Date == "" || format.Time == "" || format.DateTime == "" ||
			format.ShortDate == "" || format.ShortDateTime == "" {
			t.Errorf("%s: empty date/time pattern: %+v", locale, format)
		}
		if len(format.Months) != 12 || len(format.MonthsShort) != 12 {
			t.Errorf("%s: months = %d/%d", locale, len(format.Months), len(format.MonthsShort))
		}
		if len(format.Weekdays) != 7 || len(format.WeekdaysShort) != 7 {
			t.Errorf("%s: weekdays = %d/%d", locale, len(format.Weekdays), len(format.WeekdaysShort))
		}
		for i, value := range format.Months {
			if value == "" {
				t.Errorf("%s: empty month %d", locale, i+1)
			}
		}
		for i, value := range format.MonthsShort {
			if value == "" {
				t.Errorf("%s: empty short month %d", locale, i+1)
			}
		}
		for i, value := range format.Weekdays {
			if value == "" {
				t.Errorf("%s: empty weekday %d", locale, i)
			}
		}
		for i, value := range format.WeekdaysShort {
			if value == "" {
				t.Errorf("%s: empty short weekday %d", locale, i)
			}
		}
		if format.FirstDayOfWeek < 0 || format.FirstDayOfWeek > 6 {
			t.Errorf("%s: first day = %d", locale, format.FirstDayOfWeek)
		}
		if format.Decimal == "" || format.Thousand == "" || format.NumberGrouping <= 0 {
			t.Errorf("%s: invalid number format: %+v", locale, format)
		}
		if format.CurrencyCode == "" || format.Currency == "" ||
			format.CurrencyDecimals < 0 || format.CurrencyDecimals > 3 {
			t.Errorf("%s: incomplete currency format: %+v", locale, format)
		}
	}
	for _, locale := range []string{
		"ady", "ar-EG", "az-Cyrl", "ba", "be", "bm", "bo",
		"brx", "ce", "chr", "dsb", "dz", "en-AU", "en-CA", "es-419", "es-MX",
		"ff", "fr-CA", "fur", "gsw", "hsb", "ii", "kab", "kl", "ks", "lkt",
		"mn", "mzn", "nn", "os", "qu", "sah", "shi", "yue", "zgh",
	} {
		if _, ok := locales_ForTestOK(strings.ToLower(locale)); !ok {
			t.Errorf("CLDR locale %q missing", locale)
		}
	}
}

func locales_ForTest(locale string) Format {
	format, _ := locales_ForTestOK(locale)
	return format
}

func locales_ForTestOK(locale string) (Format, bool) {
	format, ok := locales[locale]
	return format, ok
}

func TestEveryCLDRLocaleHasData(t *testing.T) {
	data, err := os.ReadFile("testdata/cldr_locales.txt")
	if err != nil {
		t.Fatal(err)
	}
	ids := strings.Fields(string(data))
	if len(ids) != 657 {
		t.Fatalf("CLDR locale list = %d, want 657", len(ids))
	}
	for _, locale := range ids {
		format, ok := locales[strings.ToLower(locale)]
		if !ok {
			t.Errorf("CLDR locale %q is missing", locale)
			continue
		}
		if format.Date == "" || format.Time == "" || format.DateTime == "" ||
			format.ShortDate == "" || format.ShortDateTime == "" ||
			len(format.Months) != 12 || len(format.MonthsShort) != 12 ||
			len(format.Weekdays) != 7 || len(format.WeekdaysShort) != 7 ||
			format.CurrencyCode == "" || format.Currency == "" ||
			format.CurrencyDecimals < 0 || format.CurrencyDecimals > 3 {
			t.Errorf("CLDR locale %q has incomplete data", locale)
		}
	}
}

func TestCLDRPatternsUseSupportedTokens(t *testing.T) {
	allowed := map[rune]bool{}
	for _, token := range "YymnFMbEdjlwNSWztLHGhgisu aAPeOTZUcr" {
		if token != ' ' {
			allowed[token] = true
		}
	}
	for _, locale := range SupportedLocales() {
		format := locales[locale]
		for name, pattern := range map[string]string{
			"Date":          format.Date,
			"Time":          format.Time,
			"DateTime":      format.DateTime,
			"ShortDate":     format.ShortDate,
			"ShortDateTime": format.ShortDateTime,
		} {
			escaped := false
			for _, token := range pattern {
				if escaped {
					escaped = false
					continue
				}
				if token == '\\' {
					escaped = true
					continue
				}
				if (token >= 'A' && token <= 'Z') || (token >= 'a' && token <= 'z') {
					if !allowed[token] {
						t.Errorf("%s %s pattern uses unsupported token %q: %q", locale, name, token, pattern)
					}
				}
			}
			if escaped {
				t.Errorf("%s %s pattern ends with an escape: %q", locale, name, pattern)
			}
		}
	}
}

func TestIndianNumberGrouping(t *testing.T) {
	if got := NumberFormat(12345678, 0, true, "hi"); got != "1,23,45,678" {
		t.Errorf("hi grouping = %q", got)
	}
	if got := NumberFormat(12345678, 0, true, "en-us"); got != "12,345,678" {
		t.Errorf("en-us grouping = %q", got)
	}
}

func TestCurrencyFormat(t *testing.T) {
	cases := []struct {
		locale string
		value  float64
		want   string
	}{
		{"en", 1234.5, "$1,234.50"},
		{"es", 1234.5, "1.234,50 €"},
		{"ja", 1234, "￥1,234"},
		{"hi", 12345678, "₹1,23,45,678.00"},
	}
	for _, test := range cases {
		if got := CurrencyFormat(test.value, test.locale); got != test.want {
			t.Errorf("CurrencyFormat(%v, %q) = %q, want %q", test.value, test.locale, got, test.want)
		}
	}
}

func TestCuratedLocaleCurrencies(t *testing.T) {
	cases := []struct {
		locale string
		code   string
		symbol string
	}{
		{"uk", "UAH", "₴"},
		{"th", "THB", "฿"},
		{"bn", "BDT", "৳"},
		{"is", "ISK", "kr."},
		{"el", "EUR", "€"},
	}
	for _, test := range cases {
		format := ForLocale(test.locale)
		if format.CurrencyCode != test.code || format.Currency != test.symbol {
			t.Errorf("%s currency = %q/%q, want %q/%q", test.locale,
				format.CurrencyCode, format.Currency, test.code, test.symbol)
		}
	}
}

func TestAdvancedNumberFormats(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"en percent", PercentFormat(0.25, -1, "en"), "25%"},
		{"fr percent", PercentFormat(0.25, -1, "fr"), "25 %"},
		{"en percent decimals", PercentFormat(0.25, 2, "en"), "25.00%"},
		{"en scientific", ScientificFormat(1234, 2, "en"), "1.23E+3"},
		{"en compact thousands", CompactFormat(12345, -1, "en"), "12K"},
		{"en compact millions", CompactFormat(1234567, -1, "en"), "1.2M"},
		{"en ordinal 21", Ordinal(21, "en"), "21st"},
		{"en ordinal 12", Ordinal(12, "en"), "12th"},
		{"es ordinal", Ordinal(21, "es"), "21º"},
		{"fr ordinal", Ordinal(1, "fr"), "1er"},
		{"de ordinal", Ordinal(21, "de"), "21."},
		{"ar-eg digits", NumberFormat(1234.5, 1, true, "ar-eg"), "١٬٢٣٤٫٥"},
	}
	for _, test := range cases {
		if test.got != test.want {
			t.Errorf("%s = %q, want %q", test.name, test.got, test.want)
		}
	}
}

func TestCLDRNumberExtras(t *testing.T) {
	for _, locale := range SupportedLocales() {
		format := ForLocale(locale)
		if len([]rune(format.Digits)) != 10 {
			t.Errorf("%s: digits = %q", locale, format.Digits)
		}
		if format.Exponential == "" || format.PercentSymbol == "" || format.PercentDecimals < 0 {
			t.Errorf("%s: incomplete number extras: %+v", locale, format)
		}
	}
	format := ForLocale("ar-eg")
	if format.Digits != "٠١٢٣٤٥٦٧٨٩" {
		t.Errorf("ar-eg digits = %q", format.Digits)
	}
	if got := NumberFormat(1234.5, 1, true, "ar-eg"); got != "١٬٢٣٤٫٥" {
		t.Errorf("ar-eg number = %q", got)
	}
}
