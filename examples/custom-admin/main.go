package main

import (
	"github.com/rroblf01/foundry"

	_ "github.com/rroblf01/foundry/examples/custom-admin/ops"
)

func main() {
	foundry.Execute(Settings)
}
