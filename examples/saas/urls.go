package main

import (
	"github.com/rroblf01/foundry"
	"github.com/rroblf01/foundry/contrib/admin"
	"github.com/rroblf01/foundry/contrib/auth"
)

var URLs = foundry.Patterns(
	foundry.Path("accounts/login/", auth.LoginView, "login"),
	foundry.Path("accounts/logout/", auth.LogoutView, "logout"),
	foundry.Include("admin/", admin.URLs()),
)
