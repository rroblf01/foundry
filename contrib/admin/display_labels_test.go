package admin

import (
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestBooleanAndLabelDisplay(t *testing.T) {
	admin := &ModelAdmin{Schema: orm.SchemaModel{Fields: []orm.SchemaField{
		{Name: "IsStaff", Type: "BooleanField"},
		{Name: "Count", Type: "IntegerField"},
	}}}
	for value, want := range map[int64]string{0: "No", 1: "Yes"} {
		if got := admin.displayColumn("IsStaff", value); got != want {
			t.Errorf("boolean %d = %q", value, got)
		}
	}
	if got := admin.displayColumn("Count", int64(1)); got != "1" {
		t.Errorf("integer = %q", got)
	}
	if got := admin.LabelForField("IsStaff"); got != "Is staff" {
		t.Errorf("label = %q", got)
	}
}
