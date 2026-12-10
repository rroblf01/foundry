package migrations

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/internal/query"
)

// Apply executes every pending migration in order and records it. It returns
// the names of the migrations that were applied.
func Apply(ctx context.Context, connection db.DB, all []*Migration) ([]string, error) {
	if err := ensureRecorder(ctx, connection); err != nil {
		return nil, err
	}
	applied, err := Applied(ctx, connection)
	if err != nil {
		return nil, err
	}
	state := NewState()
	var newlyApplied []string

	for _, migration := range all {
		key := migrationKey(migration.App, migration.Name)
		if applied[key] {
			if err := state.Apply(migration.Operations); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			continue
		}
		if err := applyMigration(ctx, connection, migration, state); err != nil {
			return nil, err
		}
		if err := record(ctx, connection, migration.App, migration.Name); err != nil {
			return nil, err
		}
		applied[key] = true
		newlyApplied = append(newlyApplied, key)
	}
	return newlyApplied, nil
}

func applyMigration(ctx context.Context, connection db.DB, migration *Migration, state *State) error {
	tx, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	for _, operation := range migration.Operations {
		if err := applyOperation(ctx, tx, operation, state); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
		if err := state.Apply([]Operation{operation}); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
	}
	return nil
}

// sqliteAlterer is optionally implemented by the SQLite transaction. It allows
// migrations to change table structure, which SQLite does not express with
// plain ALTER TABLE statements.
type sqliteAlterer interface {
	AddColumn(ctx context.Context, table, name, declType string, defaultValue any) error
	DropColumn(ctx context.Context, table, name string) error
	RenameColumn(ctx context.Context, table, from, to string) error
	RenameTable(ctx context.Context, table, to string) error
	AlterColumnType(ctx context.Context, table, column, declType string) error
}

func applyOperation(ctx context.Context, tx db.Tx, operation Operation, state *State) error {
	isSQLite := strings.EqualFold(tx.Dialect().Name(), "sqlite")
	alterer, _ := tx.(sqliteAlterer)

	switch op := operation.(type) {
	case CreateModel:
		columns := make([]query.ColumnDef, 0, len(op.Fields))
		for _, field := range op.Fields {
			def := query.ColumnDef{
				Name:       field.Column,
				Type:       columnType(isSQLite, field.SQLType),
				NotNull:    !field.Null && !field.PrimaryKey,
				PrimaryKey: field.PrimaryKey,
				Unique:     field.Unique,
				Default:    defaultExpr(field),
			}
			if field.TargetTable != "" {
				def.References = &query.Reference{
					Table:    field.TargetTable,
					Column:   field.TargetColumn,
					OnDelete: field.OnDelete,
				}
			}
			columns = append(columns, def)
		}
		if err := execStatement(ctx, tx, &query.CreateTable{
			Name:       op.Table,
			Columns:    columns,
			PrimaryKey: append([]string(nil), op.PrimaryKey...),
			Uniques:    uniqueColumns(op.Fields, op.UniqueTogether),
		}); err != nil {
			return err
		}
		for _, index := range op.Indexes {
			if err := applyCreateIndex(ctx, tx, isSQLite, op.Table, index); err != nil {
				return err
			}
		}
		return nil

	case CreateIndex:
		return applyCreateIndex(ctx, tx, isSQLite, op.Table, IndexDef{
			Name: op.Name, Fields: op.Fields, Unique: op.Unique,
		})

	case DeleteIndex:
		return applyDropIndex(ctx, tx, isSQLite, op.Name)

	case DeleteModel:
		model, err := modelByName(state, op.Name)
		if err != nil {
			return err
		}
		return execStatement(ctx, tx, &query.DropTable{Name: model.Table})

	case AddField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.AddColumn(ctx, model.Table, op.Field.Column,
				columnType(true, op.Field.SQLType), fieldDefault(op.Field))
		}
		return execStatement(ctx, tx, &query.AddColumn{
			Table: model.Table,
			Column: query.ColumnDef{
				Name:    op.Field.Column,
				Type:    op.Field.SQLType,
				NotNull: !op.Field.Null && !op.Field.HasDefault,
				Default: defaultExpr(op.Field),
			},
		})

	case RemoveField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		field, err := fieldByName(model, op.Field)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.DropColumn(ctx, model.Table, field.Column)
		}
		return execStatement(ctx, tx, &query.DropColumn{Table: model.Table, Name: field.Column})

	case AlterField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		old, err := fieldByName(model, op.Field.Name)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.AlterColumnType(ctx, model.Table, op.Field.Column,
				columnType(true, op.Field.SQLType))
		}
		return alterPostgresField(ctx, tx, model.Table, old, op.Field)

	case RenameModel:
		model, err := modelByName(state, op.From)
		if err != nil {
			return err
		}
		newTable := op.NewTable
		if newTable == "" {
			newTable = model.Table
		}
		if alterer != nil {
			return alterer.RenameTable(ctx, model.Table, newTable)
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
			tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(newTable)))

	case RenameField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		field, err := fieldByName(model, op.From)
		if err != nil {
			return err
		}
		newColumn := op.NewColumn
		if newColumn == "" {
			newColumn = op.To
		}
		if alterer != nil {
			return alterer.RenameColumn(ctx, model.Table, field.Column, newColumn)
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
			tx.Dialect().QuoteIdent(model.Table),
			tx.Dialect().QuoteIdent(field.Column),
			tx.Dialect().QuoteIdent(newColumn)))

	case RunSQL:
		return execSQL(ctx, tx, op.SQL)
	}
	return fmt.Errorf("migrations: cannot execute %T", operation)
}

func execStatement(ctx context.Context, tx db.Tx, statement query.Statement) error {
	sql, args, err := query.Compile(tx.Dialect(), statement)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

func execSQL(ctx context.Context, tx db.Tx, statement string) error {
	_, err := tx.Exec(ctx, statement)
	return err
}

func alterPostgresField(ctx context.Context, tx db.Tx, table string, old, current FieldDef) error {
	quote := tx.Dialect().QuoteIdent
	if old.Column != current.Column {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
			quote(table), quote(old.Column), quote(current.Column))); err != nil {
			return err
		}
	}
	if old.SQLType != current.SQLType && current.SQLType != "" {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE %s",
			quote(table), quote(current.Column), current.SQLType)); err != nil {
			return err
		}
	}
	if old.Null != current.Null {
		action := "SET NOT NULL"
		if current.Null {
			action = "DROP NOT NULL"
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s %s",
			quote(table), quote(current.Column), action)); err != nil {
			return err
		}
	}
	if current.HasDefault || old.HasDefault {
		action := "DROP DEFAULT"
		if current.HasDefault {
			action = "SET DEFAULT " + sqlLiteral(current.Default)
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s %s",
			quote(table), quote(current.Column), action)); err != nil {
			return err
		}
	}
	return nil
}

func fieldByName(model *ModelState, name string) (FieldDef, error) {
	for _, field := range model.Fields {
		if field.Name == name {
			return field, nil
		}
	}
	return FieldDef{}, fmt.Errorf("migrations: field %s.%s does not exist", model.Name, name)
}

func columnType(isSQLite bool, sqlType string) string {
	if !isSQLite {
		return sqlType
	}
	lower := strings.ToLower(sqlType)
	switch {
	case strings.Contains(lower, "serial"):
		return "INTEGER"
	case strings.Contains(lower, "int"):
		return "INTEGER"
	case strings.Contains(lower, "bool"):
		return "INTEGER"
	case strings.Contains(lower, "real"), strings.Contains(lower, "double"),
		strings.Contains(lower, "numeric"), strings.Contains(lower, "float"):
		return "REAL"
	case strings.Contains(lower, "bytea"), strings.Contains(lower, "blob"):
		return "BLOB"
	default:
		return "TEXT"
	}
}

func fieldDefault(field FieldDef) any {
	if field.HasDefault && !field.AutoNow && !field.AutoNowAdd {
		return field.Default
	}
	return nil
}

func defaultExpr(field FieldDef) query.Expr {
	value := fieldDefault(field)
	if value == nil {
		return nil
	}
	return query.Raw{SQL: sqlLiteral(value)}
}

func sqlLiteral(value any) string {
	switch typed := value.(type) {
	case nil:
		return "NULL"
	case string:
		return "'" + strings.ReplaceAll(typed, "'", "''") + "'"
	case bool:
		if typed {
			return "TRUE"
		}
		return "FALSE"
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case time.Time:
		return "'" + typed.UTC().Format(time.RFC3339Nano) + "'"
	}
	return "NULL"
}

// Preview returns the SQL that a migration would execute. For SQLite, where
// structure changes are executed through the engine API, it returns
// descriptions instead of a full script.
func Preview(connection db.DB, migration *Migration) ([]string, error) {
	isSQLite := strings.EqualFold(connection.Dialect().Name(), "sqlite")
	state := NewState()
	var out []string
	for _, operation := range migration.Operations {
		switch op := operation.(type) {
		case RunSQL:
			out = append(out, op.SQL)
		case CreateModel:
			columns := make([]query.ColumnDef, 0, len(op.Fields))
			for _, field := range op.Fields {
				def := query.ColumnDef{
					Name:       field.Column,
					Type:       columnType(isSQLite, field.SQLType),
					NotNull:    !field.Null && !field.PrimaryKey,
					PrimaryKey: field.PrimaryKey,
					Unique:     field.Unique,
					Default:    defaultExpr(field),
				}
				if field.TargetTable != "" {
					def.References = &query.Reference{
						Table:    field.TargetTable,
						Column:   field.TargetColumn,
						OnDelete: field.OnDelete,
					}
				}
				columns = append(columns, def)
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.CreateTable{
				Name:       op.Table,
				Columns:    columns,
				PrimaryKey: append([]string(nil), op.PrimaryKey...),
				Uniques:    uniqueColumns(op.Fields, op.UniqueTogether),
			})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
			for _, index := range op.Indexes {
				if isSQLite {
					out = append(out, "-- CreateIndex "+index.Name)
					continue
				}
				indexSQL, _, err := query.Compile(connection.Dialect(), &query.CreateIndex{
					Name: index.Name, Table: op.Table, Columns: index.Fields, Unique: index.Unique,
				})
				if err != nil {
					return nil, err
				}
				out = append(out, indexSQL)
			}
		case CreateIndex:
			if isSQLite {
				out = append(out, "-- CreateIndex "+op.Name)
			} else {
				indexSQL, _, err := query.Compile(connection.Dialect(), &query.CreateIndex{
					Name: op.Name, Table: op.Table, Columns: op.Fields, Unique: op.Unique,
				})
				if err != nil {
					return nil, err
				}
				out = append(out, indexSQL)
			}
		case DeleteIndex:
			if isSQLite {
				out = append(out, "-- DeleteIndex "+op.Name)
			} else {
				out = append(out, "DROP INDEX "+connection.Dialect().QuoteIdent(op.Name)+";")
			}

		case DeleteModel:
			model, err := modelByName(state, op.Name)
			if err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprintf("DROP TABLE %s;", connection.Dialect().QuoteIdent(model.Table)))
		default:
			out = append(out, "-- "+op.Describe())
		}
		if err := state.Apply([]Operation{operation}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func uniqueColumns(fields []FieldDef, groups [][]string) [][]string {
	columns := make(map[string]string, len(fields))
	for _, field := range fields {
		columns[field.Name] = field.Column
	}
	out := make([][]string, 0, len(groups))
	for _, group := range groups {
		columnGroup := make([]string, 0, len(group))
		valid := true
		for _, name := range group {
			column, ok := columns[name]
			if !ok {
				valid = false
				break
			}
			columnGroup = append(columnGroup, column)
		}
		if valid && len(columnGroup) > 0 {
			out = append(out, columnGroup)
		}
	}
	return out
}

type sqliteIndexer interface {
	CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) error
	DropIndex(ctx context.Context, name string) error
}

func applyCreateIndex(ctx context.Context, tx db.Tx, isSQLite bool, table string, index IndexDef) error {
	if isSQLite {
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.CreateIndex(ctx, table, index.Name, index.Fields, index.Unique)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, &query.CreateIndex{
		Name:    index.Name,
		Table:   table,
		Columns: index.Fields,
		Unique:  index.Unique,
	})
}

func applyDropIndex(ctx context.Context, tx db.Tx, isSQLite bool, name string) error {
	if isSQLite {
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.DropIndex(ctx, name)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, &query.DropIndex{Name: name})
}
