package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
)

// Unapply reverses the last applied migration of an application. It returns
// the name of the migration that was unapplied, or an empty string when the
// application has no applied migrations.
func Unapply(ctx context.Context, connection db.DB, all []*Migration, app string) (string, error) {
	if err := ensureRecorder(ctx, connection); err != nil {
		return "", err
	}
	applied, err := Applied(ctx, connection)
	if err != nil {
		return "", err
	}
	markSquashed(all, applied)
	ordered, err := orderMigrations(all, applied)
	if err != nil {
		return "", err
	}
	state := NewState()
	snapshots := make(map[string]*State, len(ordered))
	var target *Migration
	for _, migration := range ordered {
		key := migrationKey(migration.App, migration.Name)
		if !applied[key] {
			continue
		}
		snapshots[key] = state.clone()
		if err := state.Apply(migration.Operations); err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		if migration.App == app {
			target = migration
		}
	}
	if target == nil {
		return "", nil
	}
	key := migrationKey(target.App, target.Name)
	if err := unapplyMigration(ctx, connection, target, snapshots[key]); err != nil {
		return "", err
	}
	if err := unrecordMigration(ctx, connection, target); err != nil {
		return "", err
	}
	return key, nil
}

func unapplyMigration(ctx context.Context, connection db.DB, migration *Migration, before *State) error {
	beforeStates := make([]*State, 0, len(migration.Operations))
	afterStates := make([]*State, 0, len(migration.Operations))
	current := before.clone()
	for _, operation := range migration.Operations {
		beforeStates = append(beforeStates, current.clone())
		if err := current.Apply([]Operation{operation}); err != nil {
			return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
		afterStates = append(afterStates, current.clone())
	}

	atomic := migration.Atomic == nil || *migration.Atomic
	var tx db.Tx
	if atomic {
		opened, err := connection.Begin(ctx)
		if err != nil {
			return err
		}
		tx = opened
	} else {
		tx = directTx{DB: connection}
	}
	for i := len(migration.Operations) - 1; i >= 0; i-- {
		inverse, err := inverseOperations(migration.Operations[i], beforeStates[i], afterStates[i])
		if err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
		for _, operation := range inverse {
			if err := applyOperation(ctx, tx, operation, afterStates[i]); err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
	}
	return nil
}

func inverseOperations(operation Operation, before, after *State) ([]Operation, error) {
	switch op := operation.(type) {
	case CreateModel:
		return []Operation{DeleteModel{Name: op.Name}}, nil
	case CreateJoinTable:
		return []Operation{DeleteJoinTable{Model: op.Model, Table: op.JoinTable.Table}}, nil
	case DeleteJoinTable:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		if def, ok := findJoinTable(model.ManyToMany, op.Table); ok {
			return []Operation{CreateJoinTable{Model: op.Model, JoinTable: def}}, nil
		}
		return nil, fmt.Errorf("migrations: join table %s does not exist", op.Table)
	case DeleteModel:
		model, err := modelByName(before, op.Name)
		if err != nil {
			return nil, err
		}
		fields := append([]FieldDef(nil), model.Fields...)
		groups := make([][]string, len(model.UniqueTogether))
		for i, group := range model.UniqueTogether {
			groups[i] = append([]string(nil), group...)
		}
		return []Operation{CreateModel{
			Name:           model.Name,
			Table:          model.Table,
			Fields:         fields,
			PrimaryKey:     append([]string(nil), model.PrimaryKey...),
			UniqueTogether: groups,
			Indexes:        append([]IndexDef(nil), model.Indexes...),
		}}, nil
	case AddField:
		return []Operation{RemoveField{Model: op.Model, Field: op.Field.Name}}, nil
	case RemoveField:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		field, err := fieldByName(model, op.Field)
		if err != nil {
			return nil, err
		}
		return []Operation{AddField{Model: op.Model, Field: field}}, nil
	case AlterField:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		field, err := fieldByName(model, op.Field.Name)
		if err != nil {
			return nil, err
		}
		return []Operation{AlterField{Model: op.Model, Field: field}}, nil
	case RenameIndex:
		return []Operation{RenameIndex{Model: op.Model, OldName: op.NewName, NewName: op.OldName}}, nil
	case AlterJoinTable:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		old, ok := findJoinTable(model.ManyToMany, op.From)
		if !ok {
			return nil, fmt.Errorf("migrations: join table %s does not exist", op.From)
		}
		return []Operation{AlterJoinTable{Model: op.Model, From: op.JoinTable.Table, JoinTable: old}}, nil
	case RenameModel:
		model, err := modelByName(before, op.From)
		if err != nil {
			return nil, err
		}
		return []Operation{RenameModel{From: op.To, To: op.From, NewTable: model.Table}}, nil
	case RenameField:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		field, err := fieldByName(model, op.From)
		if err != nil {
			return nil, err
		}
		return []Operation{RenameField{Model: op.Model, From: op.To, To: op.From, NewColumn: field.Column}}, nil
	case AddIndex:
		return []Operation{RemoveIndex{Model: op.Model, Name: op.Index.Name}}, nil
	case RemoveIndex:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		for _, index := range model.Indexes {
			if index.Name == op.Name {
				return []Operation{AddIndex{Model: op.Model, Index: index}}, nil
			}
		}
		return nil, fmt.Errorf("migrations: index %s.%s does not exist", op.Model, op.Name)
	case CreateIndex:
		return []Operation{DeleteIndex{Table: op.Table, Name: op.Name}}, nil
	case DeleteIndex:
		model, err := modelByTable(before, op.Table)
		if err != nil {
			return nil, err
		}
		for _, index := range model.Indexes {
			if index.Name == op.Name {
				return []Operation{CreateIndex{Table: op.Table, Name: index.Name, Fields: index.Fields, Unique: index.Unique, Using: index.Using, OpClasses: index.OpClasses, Concurrently: index.Concurrently, Condition: index.Condition, Descending: index.Descending, Expressions: index.Expressions}}, nil
			}
		}
		return nil, fmt.Errorf("migrations: index %s does not exist", op.Name)
	case AlterUniqueTogether:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		return []Operation{AlterUniqueTogether{Model: op.Model, UniqueTogether: model.UniqueTogether}}, nil
	case AlterPrimaryKey:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		return []Operation{AlterPrimaryKey{Model: op.Model, PrimaryKey: model.PrimaryKey}}, nil
	case AlterModelTable:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		return []Operation{AlterModelTable{Model: op.Model, Table: model.Table}}, nil
	case AlterOrderWithRespectTo:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		for _, field := range model.Fields {
			if field.Column == "_order" {
				return nil, nil
			}
		}
		return []Operation{RemoveField{Model: op.Model, Field: "_order"}}, nil
	case AlterModelOptions:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		return []Operation{AlterModelOptions{Model: op.Model, Options: model.Options}}, nil
	case AddConstraint:
		if op.Constraint == nil {
			return nil, fmt.Errorf("migrations: AddConstraint has no constraint")
		}
		return []Operation{RemoveConstraint{Model: op.Model, Name: op.Constraint.ConstraintName()}}, nil
	case RemoveConstraint:
		model, err := modelByName(before, op.Model)
		if err != nil {
			return nil, err
		}
		for _, constraint := range model.Constraints {
			if constraint.Name != op.Name {
				continue
			}
			if constraint.Type == "check" {
				return []Operation{AddConstraint{Model: op.Model, Constraint: CheckConstraint{Name: constraint.Name, Check: constraint.Check}}}, nil
			}
			if constraint.Type == "foreignkey" {
				return []Operation{AddConstraint{Model: op.Model, Constraint: ForeignKeyConstraint{
					Name: constraint.Name, Fields: constraint.Fields, ToTable: constraint.ToTable,
					ToColumns: constraint.ToColumns, OnDelete: constraint.OnDelete,
				}}}, nil
			}
			return []Operation{AddConstraint{Model: op.Model, Constraint: UniqueConstraint{Name: constraint.Name, Fields: constraint.Fields, Condition: constraint.Condition, Expressions: constraint.Expressions}}}, nil
		}
		return nil, fmt.Errorf("migrations: constraint %s.%s does not exist", op.Model, op.Name)
	case SeparateDatabaseAndState:
		var inverse []Operation
		for i := len(op.DatabaseOperations) - 1; i >= 0; i-- {
			reversed, err := inverseOperations(op.DatabaseOperations[i], before, after)
			if err != nil {
				return nil, err
			}
			inverse = append(inverse, reversed...)
		}
		return inverse, nil
	case RunPython:
		if op.Backward == nil {
			return nil, fmt.Errorf("migrations: RunPython has no Backward function")
		}
		return []Operation{RunPython{Forward: op.Backward}}, nil
	case RunSQL:
		if strings.TrimSpace(op.ReverseSQL) == "" {
			return nil, fmt.Errorf("migrations: RunSQL has no ReverseSQL")
		}
		return []Operation{RunSQL{SQL: op.ReverseSQL}}, nil
	}
	return nil, fmt.Errorf("migrations: cannot unapply %T", operation)
}

func (s *State) clone() *State {
	out := NewState()
	for name, model := range s.Models {
		clone := &ModelState{
			Name:               model.Name,
			Table:              model.Table,
			Fields:             append([]FieldDef(nil), model.Fields...),
			PrimaryKey:         append([]string(nil), model.PrimaryKey...),
			OrderWithRespectTo: model.OrderWithRespectTo,
			Unmanaged:          model.Unmanaged,
		}
		for _, group := range model.UniqueTogether {
			clone.UniqueTogether = append(clone.UniqueTogether, append([]string(nil), group...))
		}
		clone.Indexes = append([]IndexDef(nil), model.Indexes...)
		clone.Constraints = append([]ConstraintDef(nil), model.Constraints...)
		clone.ManyToMany = append([]JoinTableDef(nil), model.ManyToMany...)
		if model.Options != nil {
			clone.Options = make(map[string]any, len(model.Options))
			for key, value := range model.Options {
				clone.Options[key] = value
			}
		}
		out.Models[name] = clone
	}
	return out
}

// UnapplyLast reverses the most recently applied migration across all apps.
func UnapplyLast(ctx context.Context, connection db.DB, all []*Migration) (string, error) {
	names, err := UnapplySteps(ctx, connection, all, 1)
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[0], nil
}

// UnapplySteps reverses up to steps migrations in reverse application order.
func UnapplySteps(ctx context.Context, connection db.DB, all []*Migration, steps int) ([]string, error) {
	if steps <= 0 {
		return nil, nil
	}
	ordered, err := AppliedOrdered(ctx, connection)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, record := range ordered {
		if len(names) >= steps {
			break
		}
		name, err := Unapply(ctx, connection, all, record.App)
		if err != nil {
			return names, err
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}
