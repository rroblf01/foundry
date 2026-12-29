package forms

import (
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestChoiceSelectBlankOption(t *testing.T) {
	choices := Option(func(f *Field) { f.Choices = []Choice{{Value: "a", Label: "A"}} })
	render := func(field *Field) string {
		return renderWidget(field, nil, "f", "id_f", context.Background())
	}
	if got := render(ChoiceField("f", choices)); strings.Contains(got, `value=""`) {
		t.Fatalf("plain ChoiceField gained a blank option: %s", got)
	}
	if got := render(ChoiceField("f", choices, EmptyLabel("Pick <one>"))); !strings.Contains(got, `<option value="">Pick &lt;one&gt;</option><option value="a">`) {
		t.Fatalf("EmptyLabel = %s", got)
	}
	for schema, want := range map[*orm.SchemaField]bool{
		{}:                              true,
		{HasDefault: true}:              false,
		{HasDefault: true, Blank: true}: true,
	} {
		schema.Name, schema.Editable = "f", true
		schema.Choices = append(schema.Choices, orm.Choice{Value: "a", Label: "A"})
		if got := formFieldFor(*schema).EmptyLabel != ""; got != want {
			t.Errorf("%+v: blank option = %v, want %v", *schema, got, want)
		}
	}
}
