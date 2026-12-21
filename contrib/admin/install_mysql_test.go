package admin

import (
	"context"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/testcase"
)

func TestInstallHistoryMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL admin install tests")
	}
	env := testcase.New(t, testcase.WithMySQL(dsn), testcase.WithMySQLAdmin(os.Getenv("TEST_MYSQL_ADMIN_URL")), testcase.WithoutSchema())
	ctx := context.Background()
	if err := auth.Install(ctx, env.DB); err != nil {
		t.Fatalf("auth.Install: %v", err)
	}
	if err := Install(ctx, env.DB); err != nil {
		t.Fatalf("admin.Install: %v", err)
	}
	if err := Install(ctx, env.DB); err != nil {
		t.Fatalf("second admin.Install: %v", err)
	}
}
