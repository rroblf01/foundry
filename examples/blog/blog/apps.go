package blog

import (
	"github.com/rroblf01/foundry"

	_ "github.com/rroblf01/foundry/examples/blog/blog/migrations"
)

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/examples/blog/blog",
		Label:       "blog",
		Path:        "blog",
		VerboseName: "Blog",
	})
}
