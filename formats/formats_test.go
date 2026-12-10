package formats

import (
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/timezone"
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
	if locale := ForLocale("pt-BR"); locale.Date != locales["en"].Date {
		t.Fatalf("fallback = %+v", locale)
	}
	if locale := ForLocale("es-MX"); locale.Date != locales["es"].Date {
		t.Fatalf("base language = %+v", locale)
	}
}
