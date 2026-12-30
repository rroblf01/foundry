package migrations

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type appliedRecord struct {
	orm.Model
	App     string    `foundry:"CharField,max_length=100,column=app"`
	Name    string    `foundry:"CharField,max_length=200,column=name"`
	Applied time.Time `foundry:"DateTimeField,column=applied"`
}

func (appliedRecord) Meta() orm.Meta {
	return orm.Meta{TableName: "foundry_migrations", DefaultPermissions: []string{}}
}

func init() {
	_ = orm.TryRegister[appliedRecord]()
}

func ensureRecorder(ctx context.Context, connection db.DB) error {
	isSQLite := strings.EqualFold(connection.Dialect().Name(), "sqlite")
	appliedType := "TIMESTAMPTZ"
	idType := "BIGSERIAL PRIMARY KEY"
	if isSQLite {
		appliedType = "TEXT"
		idType = "INTEGER PRIMARY KEY"
	} else if strings.EqualFold(connection.Dialect().Name(), "mysql") {
		appliedType = "DATETIME(6)"
		idType = "BIGINT AUTO_INCREMENT PRIMARY KEY"
	}
	sql := fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS foundry_migrations (id %s, app TEXT NOT NULL, name TEXT NOT NULL, applied %s NOT NULL)",
		idType, appliedType,
	)
	if _, err := connection.Exec(ctx, sql); err != nil {
		return err
	}
	// Databases created by early builds have no id column; add it in place.
	if isSQLite {
		file, ok := connection.(*sqlite.DB)
		if !ok {
			return nil
		}
		columns, err := file.Columns("foundry_migrations")
		if err != nil {
			return nil
		}
		for _, column := range columns {
			if strings.EqualFold(column.Name, "id") {
				return nil
			}
		}
		return file.AddColumn(ctx, "foundry_migrations", "id", "INTEGER PRIMARY KEY", nil)
	}
	if strings.EqualFold(connection.Dialect().Name(), "mysql") {
		return nil
	}
	_, err := connection.Exec(ctx,
		"ALTER TABLE foundry_migrations ADD COLUMN IF NOT EXISTS id BIGSERIAL PRIMARY KEY")
	return err
}

// Applied returns the set of migration keys already recorded.
func Applied(ctx context.Context, connection db.DB) (map[string]bool, error) {
	restore := orm.SetDatabase(connection)
	defer restore()
	records, err := orm.Objects[appliedRecord]().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(records))
	for _, record := range records {
		out[migrationKey(record.App, record.Name)] = true
	}
	return out, nil
}

func record(ctx context.Context, connection db.DB, app, name string) error {
	restore := orm.SetDatabase(connection)
	defer restore()
	entry := appliedRecord{App: app, Name: name, Applied: time.Now().UTC()}
	if err := orm.Create(ctx, &entry); err != nil {
		return fmt.Errorf("migrations: record %s.%s: %w", app, name, err)
	}
	return nil
}

func unrecord(ctx context.Context, connection db.DB, app, name string) error {
	restore := orm.SetDatabase(connection)
	defer restore()
	_, err := orm.Objects[appliedRecord]().
		Filter("App", app).
		Filter("Name", name).
		Delete(ctx)
	if err != nil {
		return fmt.Errorf("migrations: unrecord %s.%s: %w", app, name, err)
	}
	return nil
}

// AppliedOrdered returns applied migrations from newest to oldest.
func AppliedOrdered(ctx context.Context, connection db.DB) ([]Dependency, error) {
	restore := orm.SetDatabase(connection)
	defer restore()
	records, err := orm.Objects[appliedRecord]().OrderBy("-ID").All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Dependency, 0, len(records))
	for _, record := range records {
		out = append(out, Dependency{App: record.App, Name: record.Name})
	}
	return out, nil
}
