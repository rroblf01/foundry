package auth

import (
	"context"
	"errors"
	"testing"
)

type permissionObject struct {
	OwnerID int64
}

func TestObjectPermissions(t *testing.T) {
	ResetObjectPermissions()
	defer ResetObjectPermissions()
	ctx := context.Background()
	user := &User{Username: "ada", IsActive: true}
	object := &permissionObject{OwnerID: 7}
	if HasObjectPermission(ctx, nil, "change_post", object) {
		t.Fatal("nil user allowed")
	}
	if HasObjectPermission(ctx, &User{IsSuperuser: true, IsActive: true}, "change_post", object) {
		// superuser must pass; keep going only when it fails
	} else {
		t.Fatal("superuser denied")
	}
	RegisterObjectPermission(ObjectPermissionFunc(func(_ context.Context, u *User, codename string, obj any) (bool, error) {
		post, ok := obj.(*permissionObject)
		if !ok || codename != "change_post" {
			return false, nil
		}
		return post.OwnerID == 7 && u.Username == "ada", nil
	}))
	if !user.HasObjectPerm(ctx, "change_post", object) {
		t.Fatal("owner denied")
	}
	if user.HasObjectPerm(ctx, "delete_post", object) {
		t.Fatal("unknown codename allowed")
	}
	if user.HasObjectPerm(ctx, "change_post", &permissionObject{OwnerID: 8}) {
		t.Fatal("non-owner allowed")
	}
	RegisterObjectPermission(ObjectPermissionFunc(func(context.Context, *User, string, any) (bool, error) {
		return false, errors.New("backend down")
	}))
	if user.HasObjectPerm(ctx, "change_post", &permissionObject{OwnerID: 8}) {
		t.Fatal("error checker allowed")
	}
}
