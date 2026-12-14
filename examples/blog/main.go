package main

import (
	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"

	_ "github.com/rroblf01/foundry/v3/examples/blog/blog"
)

func main() {
	engine := templates.New("templates")
	engine.AppDirs = true
	views.Engine = engine
	URLs.SetURLResolver(engine)

	foundry.Execute(Settings)
}
