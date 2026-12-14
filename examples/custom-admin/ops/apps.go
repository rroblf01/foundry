package ops

import "github.com/rroblf01/foundry/v2"

func init() {
	foundry.RegisterApp(foundry.AppConfig{
		Name:        "github.com/rroblf01/foundry/v2/examples/custom-admin/ops",
		Label:       "ops",
		Path:        "ops",
		VerboseName: "Operations",
	})
}
