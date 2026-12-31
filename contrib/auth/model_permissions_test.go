package auth

import (
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestModelPermissions(t *testing.T) {
	custom := orm.Permission{Codename: "publish_post", Name: "Can publish"}
	got := modelPermissions(orm.SchemaModel{Permissions: []orm.Permission{custom}}, "post")
	if len(got) != 5 || got[0].Codename != "add_post" || got[4] != custom {
		t.Fatalf("permissions = %+v", got)
	}
	got = modelPermissions(orm.SchemaModel{DefaultPermissionsSet: true, DefaultPermissions: []string{"view"}}, "post")
	if len(got) != 1 || got[0].Codename != "view_post" {
		t.Fatalf("narrowed permissions = %+v", got)
	}
}
