package blog

import (
	"context"
	"fmt"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/contrib/auth"
)

// "go run . seeddemo" fills an empty database for a public demo: a few posts and
// the staff user demo/demo, who may only manage posts.
func init() {
	foundry.RegisterCommand(foundry.Command{
		Name:    "seeddemo",
		Summary: "Create the sample posts and the demo user.",
		Run:     seedDemo,
	})
}

func seedDemo(ctx context.Context, env *foundry.CommandEnv, _ []string) error {
	for i, title := range []string{"Welcome to Foundry", "Django ideas in Go", "Try the admin"} {
		post := Post{
			Title: title, Slug: fmt.Sprintf("demo-%d", i+1), Published: true,
			Body: "This is a demo. Sign in at /admin/ as demo with password demo and edit it; everything is reset from time to time.",
		}
		if err := foundry.Create(ctx, &post); err != nil {
			return err
		}
	}
	// Created directly: the password is public, so validators would refuse it.
	user, err := auth.CreateUser(ctx, "demo", "demo@example.com", "demo")
	if err != nil {
		return err
	}
	user.IsStaff = true
	if err := foundry.Save(ctx, user); err != nil {
		return err
	}
	permissions, err := foundry.Objects[auth.Permission]().
		Filter("Codename__in", []string{"view_post", "add_post", "change_post", "delete_post"}).
		All(ctx)
	if err != nil {
		return err
	}
	if len(permissions) == 0 {
		return fmt.Errorf("seeddemo: run migrate first")
	}
	for i := range permissions {
		if err := user.UserPermissions.Add(ctx, &permissions[i]); err != nil {
			return err
		}
	}
	fmt.Fprintln(env.Out, "Demo data created.")
	return nil
}
