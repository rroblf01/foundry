package auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

var installTableNames = []string{
	"auth_user",
	"auth_group",
	"auth_permission",
	"auth_content_type",
	"auth_user_groups",
	"auth_group_permissions",
	"auth_user_user_permissions",
	"auth_email_address",
}

func init() {
	// As in Django, "migrate" leaves every model with its permissions.
	migrations.RegisterPostMigrate(SyncPermissions)
	migrations.RegisterTablePrerequisite(installTableNames, func(ctx context.Context, connection db.DB) error {
		return installTables(ctx, connection)
	})
}

// Install creates the auth tables when they do not exist. Projects normally do
// this through migrations; the function keeps auth usable in tests and small
// embedded deployments.
func Install(ctx context.Context, connection orm.DatabaseHandle) error {
	if err := installTables(ctx, connection); err != nil {
		return err
	}
	if err := syncPermissions(ctx, connection); err != nil {
		return err
	}
	ConnectPermissionSync()
	return nil
}

func installTables(ctx context.Context, connection orm.DatabaseHandle) error {
	dialect := strings.ToLower(connection.Dialect().Name())
	id := "BIGSERIAL PRIMARY KEY"
	boolType := "BOOLEAN"
	timestamp := "TIMESTAMPTZ"
	intType := "BIGINT"
	switch dialect {
	case "sqlite":
		id = "INTEGER PRIMARY KEY"
		boolType = "INTEGER"
		timestamp = "TEXT"
		intType = "INTEGER"
	case "mysql":
		id = "BIGINT AUTO_INCREMENT PRIMARY KEY"
		timestamp = "DATETIME(6)"
	}
	joinJoin := func(table, ownerColumn, ownerTable, targetColumn, targetTable string) string {
		if dialect == "mysql" {
			return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			%s %s NOT NULL,
			%s %s NOT NULL,
			PRIMARY KEY (%s, %s),
			FOREIGN KEY (%s) REFERENCES %s (id) ON DELETE CASCADE,
			FOREIGN KEY (%s) REFERENCES %s (id) ON DELETE CASCADE
		)`, table, ownerColumn, intType, targetColumn, intType, ownerColumn, targetColumn,
				ownerColumn, ownerTable, targetColumn, targetTable)
		}
		return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			%s %s NOT NULL REFERENCES %s (id) ON DELETE CASCADE,
			%s %s NOT NULL REFERENCES %s (id) ON DELETE CASCADE,
			PRIMARY KEY (%s, %s)
		)`, table, ownerColumn, intType, ownerTable, targetColumn, intType, targetTable,
			ownerColumn, targetColumn)
	}
	statements := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_user (
			id %s,
			username VARCHAR(150) NOT NULL UNIQUE,
			password TEXT NOT NULL,
			email TEXT NOT NULL,
			first_name TEXT NOT NULL,
			last_name TEXT NOT NULL,
			is_staff %s NOT NULL,
			is_active %s NOT NULL,
			is_superuser %s NOT NULL,
			date_joined %s NOT NULL,
			last_login %s
		)`, id, boolType, boolType, boolType, timestamp, timestamp),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_group (
			id %s,
			name VARCHAR(150) NOT NULL UNIQUE
		)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_permission (
			id %s,
			app_label TEXT NOT NULL,
			codename TEXT NOT NULL,
			name TEXT NOT NULL
		)`, id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_content_type (
			id %s,
			app_label VARCHAR(255) NOT NULL,
			model VARCHAR(255) NOT NULL,
			UNIQUE (app_label, model)
		)`, id),
		joinJoin("auth_user_groups", "user_id", "auth_user", "group_id", "auth_group"),
		joinJoin("auth_group_permissions", "group_id", "auth_group", "permission_id", "auth_permission"),
		joinJoin("auth_user_user_permissions", "user_id", "auth_user", "permission_id", "auth_permission"),
		func() string {
			if dialect == "mysql" {
				return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_email_address (
			user_id %s NOT NULL,
			email VARCHAR(320) NOT NULL,
			verified INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (user_id, email),
			FOREIGN KEY (user_id) REFERENCES auth_user (id) ON DELETE CASCADE
		)`, intType)
			}
			return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS auth_email_address (
			user_id %s NOT NULL REFERENCES auth_user (id) ON DELETE CASCADE,
			email VARCHAR(320) NOT NULL,
			verified INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (user_id, email)
		)`, intType)
		}(),
	}
	for _, statement := range statements {
		if _, err := connection.Exec(ctx, statement); err != nil {
			return fmt.Errorf("auth: install: %w", err)
		}
	}
	return nil
}
