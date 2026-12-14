package blog

import (
	"github.com/rroblf01/foundry/v2"

	_ "github.com/rroblf01/foundry/v2/examples/blog/blog/migrations"
)

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/v2/examples/blog/blog",
		Label:       "blog",
		Path:        "blog",
		VerboseName: "Blog",
	})
}
