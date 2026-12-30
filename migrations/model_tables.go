package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/orm"
)

// CreateModelTables creates the missing tables of the given models without
// recording a migration. Contributed apps that ship no migration files use it
// from RegisterModelPrerequisite.
func CreateModelTables(ctx context.Context, connection db.DB, models ...orm.SchemaModel) error {
	for _, model := range models {
		exists, err := tableExistsForMigration(ctx, connection, model.Table)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		tx, err := connection.Begin(ctx)
		if err != nil {
			return err
		}
		for _, operation := range Detect([]orm.SchemaModel{model}, NewState()) {
			var err error
			switch op := operation.(type) {
			case CreateModel:
				err = createModelTable(ctx, tx, op)
			case CreateJoinTable:
				_, err = execJoinTable(ctx, tx, strings.EqualFold(tx.Dialect().Name(), "sqlite"), op.JoinTable)
			}
			if err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("migrations: create %s: %w", model.Table, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// RegisterModelPrerequisite makes "migrate" create the tables of the models of
// a contributed app once the app's package is imported.
func RegisterModelPrerequisite(models ...orm.SchemaModel) {
	tables := make([]string, len(models))
	for i, model := range models {
		tables[i] = model.Table
	}
	RegisterTablePrerequisite(tables, func(ctx context.Context, connection db.DB) error {
		return CreateModelTables(ctx, connection, models...)
	})
}
