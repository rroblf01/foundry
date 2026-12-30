package auth

import (
	"context"
	"fmt"
	"testing"
)

func TestGroupStringAndHasPerms(t *testing.T) {
	if got := fmt.Sprint(&Group{Name: "editors"}); got != "editors" {
		t.Fatalf("group = %q", got)
	}
	ctx := context.Background()
	root := &User{IsActive: true, IsSuperuser: true}
	if ok, err := root.HasPerms(ctx, "blog.add_post", "blog.change_post"); err != nil || !ok {
		t.Fatalf("superuser HasPerms = %v, %v", ok, err)
	}
}
