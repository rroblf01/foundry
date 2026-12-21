package main

import (
	"context"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/auth"

	"github.com/rroblf01/foundry/v3/examples/blog/blog"
)

var URLs = foundry.Patterns(
	foundry.Path("healthz", web.Adapt(foundry.LivenessHandler()), "healthz"),
	foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
		"database": func(ctx context.Context) error {
			connection, err := orm.Connection(ctx, "default")
			if err != nil {
				return err
			}
			return connection.Ping(ctx)
		},
	})), "readyz"),

	foundry.Include("blog/", blog.URLs),
	foundry.Include("posts/", blog.CRUDURLs),

	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),

	foundry.Include("admin/", admin.URLs()),
)
