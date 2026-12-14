package saas

import "github.com/rroblf01/foundry/v2"

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/v2/examples/saas/saas",
		Label:       "saas",
		Path:        "saas",
		VerboseName: "SaaS",
	})
}
