package admin

import (
	"context"
	"testing"

	"github.com/rroblf01/foundry/checks"
	"github.com/rroblf01/foundry/conf"
)

func TestAdminSystemChecks(t *testing.T) {
	results := checks.Run(context.Background(), &conf.Settings{}, "admin")
	if len(results) != 0 {
		for _, result := range results {
			t.Errorf("unexpected admin check %s", result.String())
		}
	}
}
