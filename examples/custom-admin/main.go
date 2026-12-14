package main

import (
	"github.com/rroblf01/foundry/v2"

	_ "github.com/rroblf01/foundry/v2/examples/custom-admin/ops"
)

func main() {
	foundry.Execute(Settings)
}
