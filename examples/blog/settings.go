package main

import (
	"os"
	"strings"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
)

// The defaults are for development: set the variables on a public server, as
// deploy/demo does.
var secretKey = envOr("FOUNDRY_SECRET_KEY", "7MCcrXLFYJykNUfHF_0Uk6wT6mpQBv0WdhqNNxckQvKvVR0TKbDG_w")

var sessionManager = sessions.NewCookieManager(secretKey)

var Settings = foundry.Settings{
	SecretKey:    secretKey,
	Debug:        envOr("FOUNDRY_DEBUG", "true") == "true",
	AllowedHosts: strings.FieldsFunc(os.Getenv("FOUNDRY_ALLOWED_HOSTS"), func(r rune) bool { return r == ',' }),

	InstalledApps: []string{"github.com/rroblf01/foundry/v3/examples/blog/blog"},

	Databases: map[string]foundry.Database{
		"default": {
			Engine: foundry.EngineSQLite,
			Path:   envOr("FOUNDRY_DATABASE_PATH", "db.sqlite3"),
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

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
