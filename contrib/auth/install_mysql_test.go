package auth

import (
	"context"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/testcase"
)

func TestInstallMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL auth install tests")
	}
	env := testcase.New(t, testcase.WithMySQL(dsn), testcase.WithMySQLAdmin(os.Getenv("TEST_MYSQL_ADMIN_URL")), testcase.WithoutSchema())
	ctx := context.Background()
	if err := Install(ctx, env.DB); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := Install(ctx, env.DB); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	user := &User{Username: "mysql-install", Email: "mysql-install@example.com"}
	user.SetPassword("secret-pass")
	if _, err := env.DB.Exec(ctx, `INSERT INTO auth_user (username, password, email, first_name, last_name, is_staff, is_active, is_superuser, date_joined) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		user.Username, user.Password, user.Email, "", "", false, true, false, "2026-01-01 00:00:00"); err != nil {
		t.Fatalf("insert auth user: %v", err)
	}
}
