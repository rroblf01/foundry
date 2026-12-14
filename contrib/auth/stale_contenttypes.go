package auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "remove_stale_contenttypes",
		Usage:   "remove_stale_contenttypes [--noinput]",
		Summary: "Delete content types and permissions for models that no longer exist.",
		Run:     runRemoveStaleContentTypes,
	})
}

func runRemoveStaleContentTypes(ctx context.Context, env *cli.Env, args []string) error {
	for _, arg := range args {
		switch arg {
		case "--noinput", "--no-input":
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown remove_stale_contenttypes argument %q", arg)
			}
		}
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if err := Install(ctx, connection); err != nil {
		return err
	}
	valid := make(map[string]bool)
	for _, ops := range orm.Operations() {
		if ops.AppLabel == "" || ops.Name == "" {
			continue
		}
		valid[ops.AppLabel+"."+strings.ToLower(ops.Name)] = true
	}
	items, err := orm.Objects[ContentType]().All(ctx)
	if err != nil {
		return err
	}
	removed := 0
	for i := range items {
		contentType := items[i]
		key := contentType.AppLabel + "." + contentType.ModelName
		if valid[key] {
			continue
		}
		for _, action := range []string{"add", "change", "delete", "view"} {
			codename := action + "_" + contentType.ModelName
			if _, err := orm.Objects[Permission]().
				Filter("AppLabel", contentType.AppLabel).
				Filter("Codename", codename).
				Delete(ctx); err != nil {
				return err
			}
		}
		if err := orm.Delete(ctx, &contentType); err != nil {
			return err
		}
		fmt.Fprintf(env.Out, "Removed content type %s\n", key)
		removed++
	}
	if removed == 0 {
		fmt.Fprintln(env.Out, "No stale content types found.")
	}
	return nil
}
