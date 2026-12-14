package main

import (
	"github.com/rroblf01/foundry/v2"
	"github.com/rroblf01/foundry/v2/contrib/admin"
	"github.com/rroblf01/foundry/v2/contrib/auth"
)

var URLs = foundry.Patterns(
	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),
	foundry.Include("admin/", admin.URLs()),
)
