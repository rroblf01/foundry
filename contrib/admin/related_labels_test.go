package admin

import (
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestForeignKeyColumnsShowLabelsByDefault(t *testing.T) {
	_, _, ctx := newAdmin(t)
	user, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin := &ModelAdmin{Schema: orm.SchemaModel{Fields: []orm.SchemaField{
		{Name: "Owner", TargetTable: "auth_user"},
	}}}
	labels, err := admin.relationLabels(ctx, []map[string]any{{"Owner": user.ID}}, []string{"Owner"})
	if err != nil {
		t.Fatal(err)
	}
	if labels["Owner"][user.ID] != "root" {
		t.Fatalf("labels = %v", labels)
	}
	value, err := admin.readonlyValue(ctx, "Owner", user.ID)
	if err != nil || value != "root" {
		t.Fatalf("readonly value = %v, %v", value, err)
	}
}
