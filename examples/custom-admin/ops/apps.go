package ops

import "github.com/rroblf01/foundry/v3"

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/v3/examples/custom-admin/ops",
		Label:       "ops",
		Path:        "ops",
		VerboseName: "Operations",
	})
}
