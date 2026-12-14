package ops

import "github.com/rroblf01/foundry"

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/examples/custom-admin/ops",
		Label:       "ops",
		Path:        "ops",
		VerboseName: "Operations",
	})
}
