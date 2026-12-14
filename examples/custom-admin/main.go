package main

import (
	"github.com/rroblf01/foundry/v3"

	_ "github.com/rroblf01/foundry/v3/examples/custom-admin/ops"
)

func main() {
	foundry.Execute(Settings)
}
