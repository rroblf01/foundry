// Package foundry is a Django-inspired web framework for Go.
//
// Foundry brings Django's workflow to Go: declarative models backed by a
// built-in ORM, an automatic admin, migrations, template inheritance,
// middleware, forms, authentication and an interactive shell. It is
// implemented using only the Go standard library and ships with its own
// PostgreSQL and SQLite drivers, so a Foundry project has no third-party
// dependencies.
//
// # Getting started
//
// A Foundry project is a normal Go module. The entry point is main.go, which
// plays the role of Django's manage.py:
//
//	func main() {
//		foundry.Execute(settings.Settings)
//	}
//
// Management commands are available through the project binary:
//
//	go run . check
//	go run . makemigrations
//	go run . migrate
//	go run . shell
//	go run . runserver
//
// # Project layout
//
// Foundry mirrors Django's file names so that Django developers feel at home:
//
//	settings.py -> settings.go   urls.py -> urls.go
//	models.py   -> models.go     views.py -> views.go
//	admin.py    -> admin.go      apps.py  -> apps.go
//	manage.py   -> main.go       migrations/*.py -> migrations/*.go
//
// # Status
//
// Foundry is under active development. The authoritative API reference lives
// at https://pkg.go.dev/github.com/rroblf01/foundry/v3.
package foundry
