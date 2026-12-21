package yamlio

import (
	"reflect"
	"strings"
	"testing"
)

func TestMarshalUnmarshalRoundTrip(t *testing.T) {
	value := OrderedMap{
		{Key: "model", Value: "app.post"},
		{Key: "pk", Value: int64(7)},
		{Key: "fields", Value: OrderedMap{
			{Key: "title", Value: "Hello: world"},
			{Key: "published", Value: true},
			{Key: "count", Value: nil},
			{Key: "tags", Value: []any{"go", "django"}},
			{Key: "nested", Value: map[string]any{"enabled": true, "ratio": 1.5}},
		}},
	}
	data, err := Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("unmarshal %q: %v", data, err)
	}
	mapping, ok := decoded.(map[string]any)
	if !ok {
		t.Fatalf("decoded = %T", decoded)
	}
	fields := mapping["fields"].(map[string]any)
	if fields["title"] != "Hello: world" || fields["published"] != true || fields["count"] != nil {
		t.Fatalf("fields = %+v", fields)
	}
	tags := fields["tags"].([]any)
	if !reflect.DeepEqual(tags, []any{"go", "django"}) {
		t.Fatalf("tags = %#v", tags)
	}
	nested := fields["nested"].(map[string]any)
	if nested["enabled"] != true || nested["ratio"] != 1.5 {
		t.Fatalf("nested = %#v", nested)
	}
}

func TestUnmarshalDepthAndSyntaxErrors(t *testing.T) {
	deep := strings.Repeat("  ", 140)
	var builder strings.Builder
	for i := 0; i < 140; i++ {
		builder.WriteString(strings.Repeat("  ", i))
		builder.WriteString("a:\n")
	}
	builder.WriteString(deep)
	builder.WriteString("value: 1\n")
	if _, err := Unmarshal([]byte(builder.String())); err == nil || !strings.Contains(err.Error(), "deep") {
		t.Fatalf("deep YAML error = %v", err)
	}
	if _, err := Unmarshal([]byte("a:\n\tbad: 1\n")); err == nil {
		t.Fatal("tab-indented YAML accepted")
	}
	if _, err := Unmarshal([]byte("- a\n- b\n")); err != nil {
		t.Fatalf("simple sequence rejected: %v", err)
	}
	document := "[]\n"
	decoded, err := Unmarshal([]byte(document))
	if err != nil || len(decoded.([]any)) != 0 {
		t.Fatalf("empty sequence = %#v, %v", decoded, err)
	}
}
