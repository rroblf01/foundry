package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

var sessionManager = sessions.NewCookieManager("custom-admin-example-secret-change-me")

var Settings = foundry.Settings{
	SecretKey:     "custom-admin-example-secret-change-me",
	Debug:         true,
	InstalledApps: []string{"github.com/rroblf01/foundry/v3/examples/custom-admin/ops"},
	Databases: map[string]foundry.Database{
		"default": {Engine: foundry.EngineSQLite, Path: "db.sqlite3"},
	},
	Middleware: []foundry.Middleware{
		middleware.Security{},
		middleware.Session{Manager: sessionManager},
		middleware.CSRF{},
		middleware.Messages{},
		middleware.Authentication{},
	},
	TimeZone:     "UTC",
	UseTZ:        true,
	LanguageCode: "en-us",
	StaticURL:    "/static/",
	StaticRoot:   "staticfiles",
	RootHandler:  URLs,
}
