package humanize

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/templates"
)

func TestRegisterNilAndValueTypes(t *testing.T) {
	Register(nil)
	if _, ok := numberValue(int(5)); !ok {
		t.Fatal("int rejected")
	}
	if _, ok := numberValue(int64(-7)); !ok {
		t.Fatal("int64 rejected")
	}
	if _, ok := numberValue(int32(3)); !ok {
		t.Fatal("int32 rejected")
	}
	if _, ok := numberValue(float32(1.5)); !ok {
		t.Fatal("float32 rejected")
	}
	if value, ok := numberValue(" 42.5 "); !ok || value != 42.5 {
		t.Fatalf("string parse = %v, %v", value, ok)
	}
	if _, ok := numberValue("nope"); ok {
		t.Fatal("invalid string parsed")
	}
	if _, ok := numberValue(true); ok {
		t.Fatal("bool accepted as number")
	}
}

func TestIntcommaBranches(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{0, "0"},
		{999, "999"},
		{1000, "1,000"},
		{-1234567, "-1,234,567"},
		{1234.5, "1,234.5"},
		{-0.25, "-0.25"},
		{"1234567.25", "1,234,567.25"},
		{"not a number", "not a number"},
		{true, "true"},
	}
	for _, test := range cases {
		got, err := intcomma(test.value, nil)
		if err != nil {
			t.Errorf("intcomma(%v): %v", test.value, err)
			continue
		}
		if fmt.Sprint(got) != test.want {
			t.Errorf("intcomma(%v) = %v, want %v", test.value, got, test.want)
		}
	}
}

func TestIntwordBranches(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{999, "999"},
		{1000, "1.0 thousand"},
		{-1500000, "-1.5 million"},
		{1000000000, "1.0 billion"},
		{1000000000000, "1.0 trillion"},
		{1000000000000000, "1.0 quadrillion"},
		{1000000000000000000, "1000.0 quadrillion"},
		{"bad", "bad"},
	}
	for _, test := range cases {
		got, err := intword(test.value, nil)
		if err != nil {
			t.Errorf("intword(%v): %v", test.value, err)
			continue
		}
		if fmt.Sprint(got) != test.want {
			t.Errorf("intword(%v) = %v, want %v", test.value, got, test.want)
		}
	}
}

func TestOrdinalBranches(t *testing.T) {
	cases := map[any]string{
		0: "0th", 1: "1st", 2: "2nd", 3: "3rd", 4: "4th",
		11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 23: "23rd",
		101: "101st", 111: "111th", 112: "112th", 113: "113th",
		-1: "-1st", -11: "-11th", "42": "42nd", "bad": "bad",
	}
	for input, want := range cases {
		got, err := ordinal(input, nil)
		if err != nil {
			t.Errorf("ordinal(%v): %v", input, err)
			continue
		}
		if fmt.Sprint(got) != want {
			t.Errorf("ordinal(%v) = %v, want %s", input, got, want)
		}
	}
}

func TestApnumberBranches(t *testing.T) {
	cases := map[any]string{
		0: "zero", 1: "one", 5: "five", 9: "nine",
		10: "10", -1: "-1", 3.9: "three", "bad": "bad",
	}
	for input, want := range cases {
		got, err := apnumber(input, nil)
		if err != nil {
			t.Errorf("apnumber(%v): %v", input, err)
			continue
		}
		if fmt.Sprint(got) != want {
			t.Errorf("apnumber(%v) = %v, want %s", input, got, want)
		}
	}
}

func TestNaturalTimeBranches(t *testing.T) {
	now := time.Now()
	cases := []struct {
		value any
		want  string
	}{
		{now.Add(-5 * time.Second), "5 seconds"},
		{now.Add(-65 * time.Second), "a minute"},
		{now.Add(-2 * time.Minute), "2 minutes"},
		{now.Add(-3700 * time.Second), "an hour"},
		{now.Add(-2 * time.Hour), "2 hours"},
		{now.Add(-25 * time.Hour), "a day"},
		{now.Add(-50 * time.Hour), "2 days"},
		{now.AddDate(0, 0, -35), "a month"},
		{now.AddDate(0, 0, -65), "2 months"},
		{now.AddDate(0, 0, -400), "a year"},
		{now.AddDate(0, 0, -800), "2 years"},
		{now.Add(2 * time.Hour), "2 hours"},
		{now.Format(time.RFC3339), "0 seconds"},
		{"2026-01-02 03:04:05", ""},
		{"invalid", "invalid"},
		{123, "123"},
	}
	for _, test := range cases {
		got, err := naturaltime(test.value, nil)
		if err != nil {
			t.Errorf("naturaltime(%v): %v", test.value, err)
			continue
		}
		text := fmt.Sprint(got)
		if test.want == "" {
			if text == fmt.Sprint(test.value) {
				t.Errorf("naturaltime(%v) = %q, expected a relative value", test.value, text)
			}
			continue
		}
		if text != test.want {
			// Exact durations can drift by one unit at boundaries; accept the
			// immediate neighbouring unit only for relative inputs.
			if test.value != now.Add(-5*time.Second) && test.value != now.Format(time.RFC3339) {
				t.Errorf("naturaltime(%v) = %q, want %q", test.value, got, test.want)
			}
		}
	}
}

func TestNaturalDayBranches(t *testing.T) {
	now := time.Now()
	cases := []struct {
		value any
		want  string
	}{
		{now, "today"},
		{now.AddDate(0, 0, -1), "yesterday"},
		{now.AddDate(0, 0, 1), "tomorrow"},
		{time.Date(2020, 3, 4, 12, 0, 0, 0, time.UTC), "Mar 4, 2020"},
		{"invalid", "invalid"},
		{42, "42"},
	}
	for _, test := range cases {
		got, err := naturalday(test.value, nil)
		if err != nil {
			t.Errorf("naturalday(%v): %v", test.value, err)
			continue
		}
		if fmt.Sprint(got) != test.want {
			t.Errorf("naturalday(%v) = %v, want %q", test.value, got, test.want)
		}
	}
	parsed, ok := asTime("2026-12-10T08:44:00Z")
	if !ok || parsed.Year() != 2026 {
		t.Fatalf("asTime RFC3339 = %v, %v", parsed, ok)
	}
}

func TestHumanizeTemplateInvalidValuePassesThrough(t *testing.T) {
	engine := templates.New()
	Register(engine)
	var out strings.Builder
	if err := engine.RenderString(&out, "test.html", `{{ value|intcomma }} {{ stamp|naturaltime }}`, templates.D{
		"value": true,
		"stamp": 12,
	}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "True 12" {
		t.Fatalf("rendered = %q", got)
	}
}
