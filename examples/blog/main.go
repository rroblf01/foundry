package main

import (
	"github.com/rroblf01/foundry"
	"github.com/rroblf01/foundry/templates"
	"github.com/rroblf01/foundry/views"

	_ "github.com/rroblf01/foundry/examples/blog/blog"
)

func main() {
	engine := templates.New("templates")
	engine.AppDirs = true
	views.Engine = engine
	URLs.SetURLResolver(engine)

	foundry.Execute(Settings)
}
