package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

var sessionManager = sessions.NewCookieManager("7MCcrXLFYJykNUfHF_0Uk6wT6mpQBv0WdhqNNxckQvKvVR0TKbDG_w")

var Settings = foundry.Settings{
	SecretKey: "7MCcrXLFYJykNUfHF_0Uk6wT6mpQBv0WdhqNNxckQvKvVR0TKbDG_w",
	Debug:     true,

	InstalledApps: []string{"github.com/rroblf01/foundry/v3/examples/blog/blog"},

	Databases: map[string]foundry.Database{
		"default": {
			Engine: foundry.EngineSQLite,
			Path:   "db.sqlite3",
		},
	},

	Middleware: []foundry.Middleware{
		middleware.Security{},
		middleware.Session{Manager: sessionManager},
		middleware.CSRF{},
		middleware.Messages{},
		middleware.Authentication{},
	},

	Templates: []foundry.TemplateDir{
		{Dir: "templates", AppDirs: true},
	},

	TimeZone:     "UTC",
	UseTZ:        true,
	LanguageCode: "en-us",

	StaticURL:  "/static/",
	StaticRoot: "staticfiles",

	RootHandler: URLs,
}
