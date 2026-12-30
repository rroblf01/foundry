package validators

import "testing"

func TestValidators(t *testing.T) {
	empty := ""
	cases := []struct {
		name      string
		validator Validator
		good, bad []any
	}{
		{"email", Email, []any{"a.b+c@example.co.uk", "x@localhost", "", nil, &empty}, []any{"a@b", "a b@c.com", ".a@c.com", "@c.com", "a@c.123"}},
		{"url", URL, []any{"https://example.com/a?b=1", "http://127.0.0.1:8000", "ftp://files.example.org"}, []any{"example.com", "javascript:alert(1)", "http://", "http://a b.com"}},
		{"slug", Slug, []any{"a-b_1"}, []any{"a b", "ñ"}},
		{"unicode slug", UnicodeSlug, []any{"año-1"}, []any{"a b"}},
		{"uuid", UUID, []any{"123e4567-e89b-12d3-a456-426614174000"}, []any{"123"}},
		{"integer", Integer, []any{"-3", 4}, []any{"3.5"}},
		{"csv integers", CommaSeparatedIntegerList, []any{"1,2,-3"}, []any{"1,,2"}},
		{"ipv4", IPv4, []any{"10.0.0.1"}, []any{"::1", "x"}},
		{"ipv6", IPv6, []any{"::1"}, []any{"10.0.0.1"}},
		{"min value", MinValue(2), []any{2, 3.5, "9", nil}, []any{1, int64(-1)}},
		{"max value", MaxValue(2), []any{2}, []any{uint(3)}},
		{"step", StepValue(0.5), []any{1.5}, []any{1.2}},
		{"min length", MinLength(2), []any{"ñé", ""}, []any{"a"}},
		{"max length", MaxLength(2), []any{"ab", []int{1}}, []any{"abc"}},
		{"decimal", Decimal(4, 2), []any{"12.34", 0.5, "-0.25", 7}, []any{"123.4", "1.234", "12345", "a"}},
		{"extension", FileExtension("png", ".jpg"), []any{"a.PNG", "b.jpg", ""}, []any{"a.exe", "noext"}},
		{"nulls", ProhibitNullCharacters, []any{"a"}, []any{"a\x00"}},
	}
	for _, test := range cases {
		for _, good := range test.good {
			if err := test.validator(good); err != nil {
				t.Errorf("%s(%#v) = %v", test.name, good, err)
			}
		}
		for _, bad := range test.bad {
			if err := test.validator(bad); err == nil {
				t.Errorf("%s(%#v) accepted", test.name, bad)
			}
		}
	}
	if got := MinValue(2)(1).Error(); got != "Ensure this value is greater than or equal to 2." {
		t.Errorf("message = %q", got)
	}
}
