package main

import (
	"github.com/rroblf01/foundry/v2"

	"github.com/rroblf01/foundry/v2/contrib/admin"
	"github.com/rroblf01/foundry/v2/contrib/auth"

	"github.com/rroblf01/foundry/v2/examples/blog/blog"
)

var URLs = foundry.Patterns(
	foundry.Include("blog/", blog.URLs),

	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),

	foundry.Include("admin/", admin.URLs()),
)
