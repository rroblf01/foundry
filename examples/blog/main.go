package main

import (
	"github.com/rroblf01/foundry/v2"
	"github.com/rroblf01/foundry/v2/templates"
	"github.com/rroblf01/foundry/v2/views"

	_ "github.com/rroblf01/foundry/v2/examples/blog/blog"
)

func main() {
	engine := templates.New("templates")
	engine.AppDirs = true
	views.Engine = engine
	URLs.SetURLResolver(engine)

	foundry.Execute(Settings)
}
