package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

var sessionManager = sessions.NewCookieManager("saas-example-secret-key-change-in-production")

var Settings = foundry.Settings{
	SecretKey:     "saas-example-secret-key-change-in-production",
	Debug:         true,
	InstalledApps: []string{"github.com/rroblf01/foundry/v3/examples/saas/saas"},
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
