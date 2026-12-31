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

func TestPermissionNames(t *testing.T) {
	permission := Permission{AppLabel: "blog", Codename: "publish_post"}
	for name, want := range map[string]bool{"publish_post": true, "blog.publish_post": true, "shop.publish_post": false, "blog.publish": false} {
		if permission.named(name) != want {
			t.Errorf("named(%q) = %v", name, !want)
		}
	}
}
