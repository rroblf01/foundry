package saas

import "github.com/rroblf01/foundry"

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/examples/saas/saas",
		Label:       "saas",
		Path:        "saas",
		VerboseName: "SaaS",
	})
}
