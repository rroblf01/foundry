package i18n

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestPluralCategoriesByLocale(t *testing.T) {
	cases := []struct {
		locale string
		n      int
		want   string
	}{
		{"en", 1, "one"}, {"en", 2, "other"},
		{"fr", 0, "one"}, {"fr", 2, "other"},
		{"pt", 0, "one"}, {"pt", 2, "other"},
		{"ru-RU", 1, "one"}, {"ru", 2, "few"}, {"ru", 5, "many"}, {"ru", 21, "one"},
		{"pl", 1, "one"}, {"pl", 3, "few"}, {"pl", 5, "many"},
		{"cs", 1, "one"}, {"cs", 3, "few"}, {"cs", 5, "other"},
		{"sk", 2, "few"},
		{"ar", 0, "zero"}, {"ar", 1, "one"}, {"ar", 2, "two"}, {"ar", 5, "few"}, {"ar", 15, "many"}, {"ar", 100, "other"},
		{"lv", 0, "zero"}, {"lv", 1, "one"}, {"lv", 2, "other"}, {"lv", 11, "zero"}, {"lv", 21, "one"},
		{"lt", 1, "one"}, {"lt", 2, "few"}, {"lt", 10, "other"}, {"lt", 21, "one"},
		{"ro", 1, "one"}, {"ro", 0, "few"}, {"ro", 5, "few"}, {"ro", 20, "other"},
		{"sl", 1, "one"}, {"sl", 2, "two"}, {"sl", 3, "few"}, {"sl", 5, "other"},
		{"ga", 1, "one"}, {"ga", 2, "two"}, {"ga", 3, "few"}, {"ga", 7, "many"}, {"ga", 11, "other"},
		{"cy", 0, "zero"}, {"cy", 1, "one"}, {"cy", 2, "two"}, {"cy", 3, "few"}, {"cy", 6, "many"}, {"cy", 4, "other"},
		{"br", 1, "one"}, {"br", 2, "two"}, {"br", 3, "few"}, {"br", 1000000, "many"}, {"br", 5, "other"},
		{"mk", 1, "one"}, {"mk", 21, "one"}, {"mk", 11, "other"},
		{"is", 1, "one"}, {"is", 21, "one"}, {"is", 11, "other"},
		{"mt", 1, "one"}, {"mt", 0, "few"}, {"mt", 5, "few"}, {"mt", 11, "many"}, {"mt", 20, "other"},
		{"he", 1, "one"}, {"he", 2, "two"}, {"he", 3, "other"},
		{"hi", 0, "one"}, {"hi", 1, "one"}, {"hi", 2, "other"},
		{"ja", 1, "other"}, {"zh", 1, "other"}, {"ko", 2, "other"},
		{"tr", 1, "one"}, {"tr", 2, "other"},
		{"es", 1, "one"}, {"it", 2, "other"},
		{"uk", 21, "one"}, {"uk", 2, "few"}, {"uk", 5, "many"},
		{"bg", 1, "one"}, {"bg", 2, "other"},
		{"sk", 3, "few"}, {"nb", 1, "one"}, {"nb", 2, "other"},
		{"ca", 1, "one"}, {"gl", 2, "other"}, {"eu", 1, "one"},
		{"af", 1, "one"}, {"sq", 2, "other"}, {"et", 1, "one"},
		{"be", 21, "one"}, {"be", 2, "few"}, {"be", 5, "many"},
		{"mk", 1, "one"}, {"mk", 21, "one"}, {"mk", 2, "other"},
		{"bn", 0, "one"}, {"bn", 2, "other"},
		{"ur", 1, "one"}, {"ur", 2, "other"},
		{"ta", 1, "one"}, {"te", 2, "other"},
		{"ml", 1, "one"}, {"kn", 2, "other"},
		{"gu", 0, "one"}, {"mr", 1, "one"}, {"pa", 1, "one"},
		{"sw", 2, "other"}, {"ms", 1, "other"}, {"fil", 1, "one"},
		{"am", 0, "one"}, {"az", 1, "one"}, {"kk", 2, "other"},
		{"ky", 1, "one"}, {"uz", 2, "other"}, {"ne", 1, "one"},
		{"si", 0, "one"}, {"km", 1, "other"}, {"lo", 2, "other"},
		{"my", 1, "other"}, {"ka", 1, "one"}, {"hy", 2, "other"},
		{"so", 1, "one"}, {"yo", 1, "other"}, {"ig", 2, "other"},
		{"ha", 2, "other"}, {"zu", 1, "one"}, {"xh", 2, "other"},
		{"st", 1, "one"}, {"tn", 2, "other"}, {"ny", 1, "one"}, {"rw", 2, "other"},
		{"hu", 1, "one"}, {"fa", 1, "one"}, {"bs", 21, "one"},
		{"bs", 2, "few"}, {"bs", 5, "other"}, {"lb", 1, "one"},
		{"eo", 2, "other"}, {"fo", 1, "one"}, {"se", 2, "two"},
		{"gd", 1, "one"}, {"gd", 2, "two"}, {"gd", 3, "few"}, {"gd", 11, "one"},
		{"la", 1, "one"},
		{"kw", 0, "zero"}, {"kw", 1, "one"}, {"kw", 2, "two"},
		{"kw", 3, "few"}, {"kw", 21, "many"}, {"kw", 4, "other"},
		{"gv", 1, "one"}, {"gv", 2, "two"}, {"gv", 20, "few"}, {"gv", 11, "one"},
		{"ti", 0, "one"}, {"ti", 2, "other"}, {"om", 1, "one"},
		{"sn", 2, "other"}, {"lg", 1, "one"}, {"ak", 0, "one"}, {"ee", 2, "other"},
		{"fil", 4, "other"}, {"fil", 5, "one"}, {"fil", 9, "other"}, {"fil", 10, "one"},
		{"pt-PT", 0, "other"}, {"pt-PT", 1, "one"}, {"pt", 0, "one"},
		{"pt", 1000000, "many"}, {"fr", 1000000, "many"}, {"es", 1000000, "many"},
		{"it", 1000000, "many"}, {"ca", 1000000, "many"},
		{"mr", 0, "other"}, {"kn", 0, "one"}, {"vi", 0, "one"}, {"as", 0, "one"},
		{"fa", 0, "one"}, {"hy", 0, "one"}, {"zu", 0, "one"}, {"xh", 0, "other"},
	}
	for _, test := range cases {
		if got := PluralCategory(test.locale, test.n); got != test.want {
			t.Errorf("PluralCategory(%q, %d) = %q, want %q", test.locale, test.n, got, test.want)
		}
	}
}

func TestPluralCategoryMetadata(t *testing.T) {
	expected := map[string][]string{
		"ar": {"zero", "one", "two", "few", "many", "other"},
		"ru": {"one", "few", "many", "other"},
		"cs": {"one", "few", "other"},
		"ja": {"other"},
		"en": {"one", "other"},
		"fr": {"one", "many", "other"},
		"pt": {"one", "many", "other"},
	}
	for locale, want := range expected {
		got := PluralCategories(locale)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("PluralCategories(%q) = %v, want %v", locale, got, want)
		}
	}
	got := PluralCategories("ru")
	got[0] = "mutated"
	if PluralCategories("ru")[0] != "one" {
		t.Error("PluralCategories returned shared storage")
	}
}

func TestNGettextUsesCLDRCategories(t *testing.T) {
	cases := []struct {
		locale string
		n      int
		forms  []string
		want   string
	}{
		{"cs", 1, []string{"jeden", "několik", "ostatní"}, "jeden"},
		{"cs", 3, []string{"jeden", "několik", "ostatní"}, "několik"},
		{"cs", 8, []string{"jeden", "několik", "ostatní"}, "ostatní"},
		{"ro", 0, []string{"unu", "câteva", "altele"}, "câteva"},
		{"ro", 20, []string{"unu", "câteva", "altele"}, "altele"},
		{"sl", 2, []string{"ena", "dve", "tri", "drugo"}, "dve"},
	}
	for _, test := range cases {
		catalog := NewCatalog(test.locale)
		catalog.Messages["item"] = Translation{ID: "item", Plural: "items", Strings: test.forms}
		if got := catalog.NGettext("item", "items", test.n); got != test.want {
			t.Errorf("%s/%d = %q, want %q", test.locale, test.n, got, test.want)
		}
	}
}

func TestPluralCategoryMatchesCLDRSamples(t *testing.T) {
	file, err := os.Open("testdata/cldr_plural_samples.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	samples := 0
	locales := make(map[string]bool)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			t.Fatalf("malformed sample %q", line)
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil {
			t.Fatalf("malformed count in %q", line)
		}
		samples++
		locales[parts[0]] = true
		if got := PluralCategory(parts[0], n); got != parts[2] {
			t.Errorf("PluralCategory(%q, %d) = %q, want %q", parts[0], n, got, parts[2])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(locales) != 225 {
		t.Errorf("sample locales = %d, want 225", len(locales))
	}
	if samples < 5000 {
		t.Errorf("samples = %d, want at least 5000", samples)
	}
}

func TestPluralCategoryMatchesCLDRDecimals(t *testing.T) {
	file, err := os.Open("testdata/cldr_plural_decimals.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	samples := 0
	locales := make(map[string]bool)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			t.Fatalf("malformed decimal sample %q", line)
		}
		samples++
		locales[parts[0]] = true
		got, err := PluralCategoryDecimal(parts[0], parts[1])
		if err != nil {
			t.Errorf("PluralCategoryDecimal(%q, %q): %v", parts[0], parts[1], err)
			continue
		}
		if got != parts[2] {
			t.Errorf("PluralCategoryDecimal(%q, %q) = %q, want %q", parts[0], parts[1], got, parts[2])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(locales) != 225 {
		t.Errorf("decimal sample locales = %d, want 225", len(locales))
	}
	if samples < 1000 {
		t.Errorf("decimal samples = %d, want at least 1000", samples)
	}
}

func TestPluralDecimalOperands(t *testing.T) {
	cases := []struct {
		locale string
		value  string
		want   string
	}{
		{"en", "1", "one"},
		{"en", "1.0", "other"},
		{"en", "1.5", "other"},
		{"tr", "1.0", "one"},
		{"fr", "1.5", "one"},
		{"cs", "1.5", "many"},
		{"bs", "1.2", "few"},
		{"bs", "1.0", "other"},
		{"ru", "1.5", "other"},
	}
	for _, test := range cases {
		got, err := PluralCategoryDecimal(test.locale, test.value)
		if err != nil {
			t.Fatalf("%s/%s: %v", test.locale, test.value, err)
		}
		if got != test.want {
			t.Errorf("PluralCategoryDecimal(%q, %q) = %q, want %q", test.locale, test.value, got, test.want)
		}
	}
	if got := PluralCategoryFloat("en", 1.5); got != "other" {
		t.Errorf("PluralCategoryFloat = %q", got)
	}
	if got := PluralCategoryFloat("en", 1); got != "one" {
		t.Errorf("PluralCategoryFloat integer = %q", got)
	}
	categories := PluralCategoriesFloat("cs")
	joined := strings.Join(categories, ",")
	for _, want := range []string{"one", "few", "many", "other"} {
		if !strings.Contains(joined, want) {
			t.Errorf("PluralCategoriesFloat(cs) = %v, missing %s", categories, want)
		}
	}
}
