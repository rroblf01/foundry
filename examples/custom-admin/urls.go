package main

import (
	"github.com/rroblf01/foundry"
	"github.com/rroblf01/foundry/contrib/auth"

	"github.com/rroblf01/foundry/examples/custom-admin/ops"
)

var URLs = foundry.Patterns(
	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),
	foundry.Include("ops/", ops.Site.URLs()),
)
