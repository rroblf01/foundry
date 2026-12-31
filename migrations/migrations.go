// Package migrations implements Foundry's database migrations: an operation
// IR, a recorder, an executor, autodetection and Go code generation.
package migrations

import (
	"context"
	"fmt"
	"github.com/rroblf01/foundry/v3/internal/query"
	"sort"
	"strings"
	"sync"
)

// Dependency points at another migration that must run first.
type Dependency struct {
	App  string
	Name string
}

// FieldDef describes one column inside a migration operation.
type FieldDef struct {
	Name          string
	Column        string
	Type          string
	SQLType       string
	PrimaryKey    bool
	Auto          bool
	Null          bool
	Unique        bool
	HasDefault    bool
	Default       any
	AutoNowAdd    bool
	AutoNow       bool
	MaxLength     int
	TargetTable   string
	TargetColumn  string
	TargetColumns []string
	OnDelete      string
	// Generated is the expression of a column computed by the database.
	Generated string
}

// ModelState is the in-memory schema of one model while migrations are
// replayed.
type ModelState struct {
	Name               string
	Table              string
	Fields             []FieldDef
	PrimaryKey         []string
	UniqueTogether     [][]string
	Indexes            []IndexDef
	Constraints        []ConstraintDef
	ManyToMany         []JoinTableDef
	Options            map[string]any
	OrderWithRespectTo string
	Unmanaged          bool
}

// JoinTableDef describes an implicit many-to-many join table.
type JoinTableDef struct {
	Name             string
	Table            string
	OwnerTable       string
	OwnerColumn      string
	OwnerPrimaryKey  string
	OwnerColumnType  string
	TargetTable      string
	TargetColumn     string
	TargetPrimaryKey string
	TargetColumnType string
}

// IndexDef is an index in the migration IR. Fields are column names.
type IndexDef struct {
	Name         string
	Fields       []string
	Unique       bool
	Using        string
	OpClasses    []string
	Concurrently bool
	Condition    string
	Descending   []string
	// Expressions are indexed SQL expressions, used instead of Fields.
	Expressions []string
}

// State is the schema reconstructed from a set of migrations.
type State struct {
	Models map[string]*ModelState
}

// NewState returns an empty schema state.
func NewState() *State {
	return &State{Models: make(map[string]*ModelState)}
}

// Apply replays operations into the state.
func (s *State) Apply(operations []Operation) error {
	for _, operation := range operations {
		if err := operation.apply(s); err != nil {
			return err
		}
	}
	return nil
}

// Operation is one schema change.
type Operation interface {
	apply(*State) error
	Describe() string
}

// CreateModel creates a table.
type CreateModel struct {
	Name           string
	Table          string
	Fields         []FieldDef
	PrimaryKey     []string
	UniqueTogether [][]string
	Indexes        []IndexDef
	Unmanaged      bool
}

func (op CreateModel) Describe() string { return "CreateModel " + op.Name }

func (op CreateModel) apply(state *State) error {
	if _, exists := state.Models[op.Name]; exists {
		return fmt.Errorf("migrations: model %s already exists", op.Name)
	}
	fields := append([]FieldDef(nil), op.Fields...)
	groups := make([][]string, len(op.UniqueTogether))
	for i, group := range op.UniqueTogether {
		groups[i] = append([]string(nil), group...)
	}
	state.Models[op.Name] = &ModelState{
		Name:           op.Name,
		Table:          op.Table,
		Fields:         fields,
		PrimaryKey:     append([]string(nil), op.PrimaryKey...),
		UniqueTogether: groups,
		Indexes:        append([]IndexDef(nil), op.Indexes...),
		Unmanaged:      op.Unmanaged,
	}
	return nil
}

// DeleteModel drops a table.
type DeleteModel struct {
	Name string
}

func (op DeleteModel) Describe() string { return "DeleteModel " + op.Name }

func (op DeleteModel) apply(state *State) error {
	if _, exists := state.Models[op.Name]; !exists {
		return fmt.Errorf("migrations: model %s does not exist", op.Name)
	}
	delete(state.Models, op.Name)
	return nil
}

// CreateJoinTable creates an implicit many-to-many join table.
type CreateJoinTable struct {
	Model     string
	JoinTable JoinTableDef
}

func (op CreateJoinTable) Describe() string { return "CreateJoinTable " + op.JoinTable.Table }

func (op CreateJoinTable) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if op.JoinTable.Table == "" || op.JoinTable.OwnerColumn == "" || op.JoinTable.TargetColumn == "" {
		return fmt.Errorf("migrations: CreateJoinTable %s needs a table and columns", op.Model)
	}
	filtered := model.ManyToMany[:0]
	for _, existing := range model.ManyToMany {
		if existing.Table != op.JoinTable.Table {
			filtered = append(filtered, existing)
		}
	}
	model.ManyToMany = append(filtered, op.JoinTable)
	return nil
}

// DeleteJoinTable drops an implicit many-to-many join table.
type DeleteJoinTable struct {
	Model string
	Table string
}

func (op DeleteJoinTable) Describe() string { return "DeleteJoinTable " + op.Table }

func (op DeleteJoinTable) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	filtered := model.ManyToMany[:0]
	for _, existing := range model.ManyToMany {
		if existing.Table != op.Table {
			filtered = append(filtered, existing)
		}
	}
	model.ManyToMany = filtered
	return nil
}

// AlterJoinTable renames an implicit join table and its columns, keeping the
// links. From is the current table name.
type AlterJoinTable struct {
	Model     string
	From      string
	JoinTable JoinTableDef
}

func (op AlterJoinTable) Describe() string {
	return "AlterJoinTable " + op.From + " -> " + op.JoinTable.Table
}

func (op AlterJoinTable) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	for i := range model.ManyToMany {
		if model.ManyToMany[i].Table == op.From {
			model.ManyToMany[i] = op.JoinTable
			return nil
		}
	}
	return fmt.Errorf("migrations: AlterJoinTable %s: join table %s does not exist", op.Model, op.From)
}

// joinTableRenames lists the column renames AlterJoinTable needs, after the
// table itself has been renamed.
func joinTableRenames(state *State, op AlterJoinTable) ([]query.RenameColumn, error) {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return nil, err
	}
	for _, old := range model.ManyToMany {
		if old.Table != op.From {
			continue
		}
		var renames []query.RenameColumn
		for _, column := range [][2]string{{old.OwnerColumn, op.JoinTable.OwnerColumn}, {old.TargetColumn, op.JoinTable.TargetColumn}} {
			if column[0] != column[1] {
				renames = append(renames, query.RenameColumn{Table: op.JoinTable.Table, From: column[0], To: column[1]})
			}
		}
		return renames, nil
	}
	return nil, fmt.Errorf("migrations: AlterJoinTable %s: join table %s does not exist", op.Model, op.From)
}

// CreateIndex adds an index to an existing table.
type CreateIndex struct {
	Table        string
	Name         string
	Fields       []string
	Unique       bool
	Using        string
	OpClasses    []string
	Concurrently bool
	Condition    string
	Descending   []string
	Expressions  []string
}

func (op CreateIndex) Describe() string { return "CreateIndex " + op.Name }

func (op CreateIndex) apply(state *State) error {
	model, err := modelByTable(state, op.Table)
	if err != nil {
		return err
	}
	for _, index := range model.Indexes {
		if index.Name == op.Name {
			return nil
		}
	}
	model.Indexes = append(model.Indexes, IndexDef{
		Name:         op.Name,
		Fields:       append([]string(nil), op.Fields...),
		Unique:       op.Unique,
		Using:        op.Using,
		OpClasses:    append([]string(nil), op.OpClasses...),
		Concurrently: op.Concurrently,
		Condition:    op.Condition,
		Descending:   append([]string(nil), op.Descending...),
		Expressions:  append([]string(nil), op.Expressions...),
	})
	return nil
}

// DeleteIndex removes an index.
type DeleteIndex struct {
	Table string
	Name  string
}

func (op DeleteIndex) Describe() string { return "DeleteIndex " + op.Name }

func (op DeleteIndex) apply(state *State) error {
	model, err := modelByTable(state, op.Table)
	if err != nil {
		return err
	}
	filtered := model.Indexes[:0]
	for _, index := range model.Indexes {
		if index.Name != op.Name {
			filtered = append(filtered, index)
		}
	}
	model.Indexes = filtered
	return nil
}

// AddField adds a column.
type AddField struct {
	Model string
	Field FieldDef
}

func (op AddField) Describe() string { return "AddField " + op.Model + "." + op.Field.Name }

func (op AddField) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	model.Fields = append(model.Fields, op.Field)
	return nil
}

// RemoveField removes a column.
type RemoveField struct {
	Model string
	Field string
}

func (op RemoveField) Describe() string { return "RemoveField " + op.Model + "." + op.Field }

func (op RemoveField) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	removedColumn := ""
	filtered := model.Fields[:0]
	for _, field := range model.Fields {
		if field.Name != op.Field {
			filtered = append(filtered, field)
			continue
		}
		removedColumn = field.Column
	}
	model.Fields = filtered
	if removedColumn != "" {
		kept := model.PrimaryKey[:0]
		for _, column := range model.PrimaryKey {
			if column != removedColumn {
				kept = append(kept, column)
			}
		}
		model.PrimaryKey = kept
		indexes := model.Indexes[:0]
		for _, index := range model.Indexes {
			referencesRemoved := false
			for _, column := range index.Fields {
				if column == removedColumn {
					referencesRemoved = true
					break
				}
			}
			if !referencesRemoved {
				indexes = append(indexes, index)
			}
		}
		model.Indexes = indexes
	}
	groups := model.UniqueTogether[:0]
	for _, group := range model.UniqueTogether {
		keep := true
		for _, name := range group {
			if name == op.Field {
				keep = false
				break
			}
		}
		if keep {
			groups = append(groups, group)
		}
	}
	model.UniqueTogether = groups
	return nil
}

// AlterUniqueTogether replaces the unique_together groups of a model. Groups
// contain Go field names, like Meta.UniqueTogether.
type AlterUniqueTogether struct {
	Model          string
	UniqueTogether [][]string
}

func (op AlterUniqueTogether) Describe() string {
	return "AlterUniqueTogether " + op.Model
}

func (op AlterUniqueTogether) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	groups := make([][]string, len(op.UniqueTogether))
	for i, group := range op.UniqueTogether {
		groups[i] = append([]string(nil), group...)
	}
	model.UniqueTogether = groups
	return nil
}

// AddIndex adds a declarative index to a model.
type AddIndex struct {
	Model string
	Index IndexDef
}

func (op AddIndex) Describe() string { return "AddIndex " + op.Model + "." + op.Index.Name }

func (op AddIndex) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if op.Index.Name == "" || len(op.Index.Fields) == 0 && len(op.Index.Expressions) == 0 {
		return fmt.Errorf("migrations: AddIndex %s needs a name and fields", op.Model)
	}
	for _, column := range op.Index.Fields {
		found := false
		for _, field := range model.Fields {
			if field.Column == column {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("migrations: AddIndex %s references unknown column %q", op.Model, column)
		}
	}
	filtered := model.Indexes[:0]
	for _, index := range model.Indexes {
		if index.Name != op.Index.Name {
			filtered = append(filtered, index)
		}
	}
	model.Indexes = append(filtered, IndexDef{
		Name:         op.Index.Name,
		Fields:       append([]string(nil), op.Index.Fields...),
		Unique:       op.Index.Unique,
		Using:        op.Index.Using,
		OpClasses:    append([]string(nil), op.Index.OpClasses...),
		Concurrently: op.Index.Concurrently,
		Condition:    op.Index.Condition,
		Descending:   append([]string(nil), op.Index.Descending...),
		Expressions:  append([]string(nil), op.Index.Expressions...),
	})
	return nil
}

// RemoveIndex removes a declarative index.
type RemoveIndex struct {
	Model string
	Name  string
}

func (op RemoveIndex) Describe() string { return "RemoveIndex " + op.Model + "." + op.Name }

func (op RemoveIndex) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	filtered := model.Indexes[:0]
	for _, index := range model.Indexes {
		if index.Name != op.Name {
			filtered = append(filtered, index)
		}
	}
	model.Indexes = filtered
	return nil
}

// RenameIndex renames a declarative index.
type RenameIndex struct {
	Model   string
	OldName string
	NewName string
}

func (op RenameIndex) Describe() string {
	return "RenameIndex " + op.Model + "." + op.OldName + " -> " + op.NewName
}

func (op RenameIndex) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	for i := range model.Indexes {
		if model.Indexes[i].Name == op.OldName {
			model.Indexes[i].Name = op.NewName
			return nil
		}
	}
	return fmt.Errorf("migrations: index %s.%s does not exist", op.Model, op.OldName)
}

// AlterModelTable changes the database table of a model.
type AlterModelTable struct {
	Model string
	Table string
}

func (op AlterModelTable) Describe() string { return "AlterModelTable " + op.Model }

func (op AlterModelTable) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if strings.TrimSpace(op.Table) == "" {
		return fmt.Errorf("migrations: AlterModelTable %s has no table", op.Model)
	}
	renameReferencedTable(state, model.Table, op.Table)
	model.Table = op.Table
	return nil
}

// AlterOrderWithRespectTo adds Django's _order column and the unique
// (parent, _order) constraint.
type AlterOrderWithRespectTo struct {
	Model              string
	OrderWithRespectTo string
}

func (op AlterOrderWithRespectTo) Describe() string {
	return "AlterOrderWithRespectTo " + op.Model + "." + op.OrderWithRespectTo
}

func (op AlterOrderWithRespectTo) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if op.OrderWithRespectTo == "" {
		return fmt.Errorf("migrations: AlterOrderWithRespectTo %s has no parent field", op.Model)
	}
	parent, err := fieldByName(model, op.OrderWithRespectTo)
	if err != nil {
		return err
	}
	if parent.Type != "ForeignKey" && parent.Type != "OneToOne" {
		return fmt.Errorf("migrations: order_with_respect_to field %s.%s is not a relation", op.Model, op.OrderWithRespectTo)
	}
	found := false
	for _, field := range model.Fields {
		if field.Column == "_order" {
			found = true
			break
		}
	}
	if !found {
		model.Fields = append(model.Fields, FieldDef{
			Name: "_order", Column: "_order", Type: "IntegerField", SQLType: "integer", Null: true,
		})
	}
	model.OrderWithRespectTo = op.OrderWithRespectTo
	return nil
}

// AlterModelOptions changes model metadata options in migration state.
type AlterModelOptions struct {
	Model   string
	Options map[string]any
}

func (op AlterModelOptions) Describe() string { return "AlterModelOptions " + op.Model }

func (op AlterModelOptions) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	model.Options = make(map[string]any, len(op.Options))
	for key, value := range op.Options {
		model.Options[key] = value
	}
	return nil
}

// SeparateDatabaseAndState applies database operations and state operations
// independently, like Django's operation of the same name.
type SeparateDatabaseAndState struct {
	DatabaseOperations []Operation
	StateOperations    []Operation
}

func (op SeparateDatabaseAndState) Describe() string { return "SeparateDatabaseAndState" }

func (op SeparateDatabaseAndState) apply(state *State) error {
	return state.Apply(op.StateOperations)
}

// Constraint is a database constraint added by AddConstraint.
type Constraint interface {
	ConstraintName() string
}

// CheckConstraint adds a CHECK expression.
type CheckConstraint struct {
	Name  string
	Check string
}

// ConstraintName implements Constraint.
func (c CheckConstraint) ConstraintName() string { return c.Name }

// UniqueConstraint adds a UNIQUE constraint over columns.
type UniqueConstraint struct {
	Name   string
	Fields []string
	// Condition makes the constraint apply only to matching rows, as a
	// partial unique index (PostgreSQL and SQLite).
	Condition string
	// Expressions are indexed SQL expressions, used instead of Fields.
	Expressions []string
}

// ConstraintName implements Constraint.
func (c UniqueConstraint) ConstraintName() string { return c.Name }

// ForeignKeyConstraint adds a foreign key over one or more columns.
type ForeignKeyConstraint struct {
	Name      string
	Fields    []string
	ToTable   string
	ToColumns []string
	OnDelete  string
}

// ConstraintName implements Constraint.
func (c ForeignKeyConstraint) ConstraintName() string { return c.Name }

// ConstraintDef is the serialised state of a constraint.
type ConstraintDef struct {
	Name   string
	Type   string
	Check  string
	Fields []string
	// Condition is the SQL condition of a partial unique constraint.
	Condition string
	// ToTable, ToColumns and OnDelete describe a foreign key.
	ToTable   string
	ToColumns []string
	OnDelete  string
	// Expressions are indexed SQL expressions, used instead of Fields.
	Expressions []string
}

// AddConstraint adds a check, unique or foreign key constraint.
type AddConstraint struct {
	Model      string
	Constraint Constraint
}

func (op AddConstraint) Describe() string {
	if op.Constraint == nil {
		return "AddConstraint " + op.Model
	}
	return "AddConstraint " + op.Model + "." + op.Constraint.ConstraintName()
}

func (op AddConstraint) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if op.Constraint == nil || op.Constraint.ConstraintName() == "" {
		return fmt.Errorf("migrations: AddConstraint %s has no name", op.Model)
	}
	var definition ConstraintDef
	switch constraint := op.Constraint.(type) {
	case CheckConstraint:
		if constraint.Check == "" {
			return fmt.Errorf("migrations: check constraint %s is empty", constraint.Name)
		}
		definition = ConstraintDef{Name: constraint.Name, Type: "check", Check: constraint.Check}
	case UniqueConstraint:
		if len(constraint.Fields) == 0 && len(constraint.Expressions) == 0 {
			return fmt.Errorf("migrations: unique constraint %s has no fields", constraint.Name)
		}
		definition = ConstraintDef{
			Name: constraint.Name, Type: "unique", Fields: append([]string(nil), constraint.Fields...),
			Condition: constraint.Condition, Expressions: append([]string(nil), constraint.Expressions...),
		}
	case ForeignKeyConstraint:
		if len(constraint.Fields) == 0 || constraint.ToTable == "" || len(constraint.Fields) != len(constraint.ToColumns) {
			return fmt.Errorf("migrations: foreign key constraint %s is incomplete", constraint.Name)
		}
		definition = ConstraintDef{
			Name: constraint.Name, Type: "foreignkey", Fields: append([]string(nil), constraint.Fields...),
			ToTable: constraint.ToTable, ToColumns: append([]string(nil), constraint.ToColumns...), OnDelete: constraint.OnDelete,
		}
	default:
		return fmt.Errorf("migrations: unsupported constraint %T", op.Constraint)
	}
	filtered := model.Constraints[:0]
	for _, existing := range model.Constraints {
		if existing.Name != definition.Name {
			filtered = append(filtered, existing)
		}
	}
	model.Constraints = append(filtered, definition)
	return nil
}

// RemoveConstraint removes a named constraint.
type RemoveConstraint struct {
	Model string
	Name  string
}

func (op RemoveConstraint) Describe() string { return "RemoveConstraint " + op.Model + "." + op.Name }

func (op RemoveConstraint) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	filtered := model.Constraints[:0]
	for _, constraint := range model.Constraints {
		if constraint.Name != op.Name {
			filtered = append(filtered, constraint)
		}
	}
	model.Constraints = filtered
	return nil
}

// AlterPrimaryKey replaces a model's primary key. PrimaryKey contains column
// names, matching CreateModel.PrimaryKey.
type AlterPrimaryKey struct {
	Model      string
	PrimaryKey []string
}

func (op AlterPrimaryKey) Describe() string {
	return "AlterPrimaryKey " + op.Model
}

func (op AlterPrimaryKey) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	if len(op.PrimaryKey) == 0 {
		return fmt.Errorf("migrations: AlterPrimaryKey %s has no columns", op.Model)
	}
	seen := make(map[string]bool)
	for _, column := range op.PrimaryKey {
		found := false
		for _, field := range model.Fields {
			if field.Column == column {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("migrations: AlterPrimaryKey %s references unknown column %q", op.Model, column)
		}
		if seen[column] {
			return fmt.Errorf("migrations: AlterPrimaryKey %s repeats column %q", op.Model, column)
		}
		seen[column] = true
	}
	model.PrimaryKey = append([]string(nil), op.PrimaryKey...)
	for i := range model.Fields {
		model.Fields[i].PrimaryKey = len(op.PrimaryKey) == 1 && model.Fields[i].Column == op.PrimaryKey[0]
	}
	return nil
}

// AlterField replaces a column definition.
type AlterField struct {
	Model string
	Field FieldDef
}

func (op AlterField) Describe() string { return "AlterField " + op.Model + "." + op.Field.Name }

func (op AlterField) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	for i := range model.Fields {
		if model.Fields[i].Name != op.Field.Name {
			continue
		}
		oldColumn := model.Fields[i].Column
		model.Fields[i] = op.Field
		for j, column := range model.PrimaryKey {
			if column == oldColumn {
				model.PrimaryKey[j] = op.Field.Column
			}
		}
		return nil
	}
	return fmt.Errorf("migrations: field %s.%s does not exist", op.Model, op.Field.Name)
}

// RenameModel renames a model and, optionally, its table.
type RenameModel struct {
	From     string
	To       string
	NewTable string
}

func (op RenameModel) Describe() string { return "RenameModel " + op.From + " -> " + op.To }

func (op RenameModel) apply(state *State) error {
	model, err := modelByName(state, op.From)
	if err != nil {
		return err
	}
	delete(state.Models, op.From)
	model.Name = op.To
	if op.NewTable != "" && op.NewTable != model.Table {
		// Foreign keys follow a renamed table in the database.
		others := []*ModelState{model}
		for _, other := range state.Models {
			others = append(others, other)
		}
		for _, other := range others {
			for i := range other.Fields {
				if other.Fields[i].TargetTable == model.Table {
					other.Fields[i].TargetTable = op.NewTable
				}
			}
			for i := range other.Constraints {
				if other.Constraints[i].ToTable == model.Table {
					other.Constraints[i].ToTable = op.NewTable
				}
			}
			for i := range other.ManyToMany {
				if other.ManyToMany[i].TargetTable == model.Table {
					other.ManyToMany[i].TargetTable = op.NewTable
				}
				if other.ManyToMany[i].OwnerTable == model.Table {
					other.ManyToMany[i].OwnerTable = op.NewTable
				}
			}
		}
		model.Table = op.NewTable
	}
	state.Models[op.To] = model
	return nil
}

// RenameField renames a column.
type RenameField struct {
	Model     string
	From      string
	To        string
	NewColumn string
}

func (op RenameField) Describe() string {
	return "RenameField " + op.Model + "." + op.From + " -> " + op.To
}

func (op RenameField) apply(state *State) error {
	model, err := modelByName(state, op.Model)
	if err != nil {
		return err
	}
	for i := range model.Fields {
		if model.Fields[i].Name == op.From {
			oldColumn := model.Fields[i].Column
			model.Fields[i].Name = op.To
			if op.NewColumn != "" {
				model.Fields[i].Column = op.NewColumn
			}
			for j, column := range model.PrimaryKey {
				if column == oldColumn {
					model.PrimaryKey[j] = model.Fields[i].Column
				}
			}
			for _, group := range model.UniqueTogether {
				for j, name := range group {
					if name == op.From {
						group[j] = op.To
					}
				}
			}
			if column := model.Fields[i].Column; column != oldColumn {
				renameColumnReferences(model, oldColumn, column)
				renameReferencedColumn(state, model.Table, oldColumn, column)
			}
			return nil
		}
	}
	return fmt.Errorf("migrations: field %s.%s does not exist", op.Model, op.From)
}

// renameColumnReferences follows a renamed column in indexes and unique
// constraints, as the database does.
// renameReferencedTable follows a table rename in foreign key constraints.
func renameReferencedTable(state *State, from, to string) {
	for _, model := range state.Models {
		for i := range model.Constraints {
			if model.Constraints[i].ToTable == from {
				model.Constraints[i].ToTable = to
			}
		}
	}
}

// renameReferencedColumn follows a column rename in foreign keys pointing at
// table.
func renameReferencedColumn(state *State, table, from, to string) {
	for _, model := range state.Models {
		for i, constraint := range model.Constraints {
			if constraint.ToTable != table {
				continue
			}
			columns := append([]string(nil), constraint.ToColumns...)
			for j := range columns {
				if columns[j] == from {
					columns[j] = to
				}
			}
			model.Constraints[i].ToColumns = columns
		}
	}
}

func renameColumnReferences(model *ModelState, from, to string) {
	renamed := func(columns []string) []string {
		out := append([]string(nil), columns...)
		for i := range out {
			if out[i] == from {
				out[i] = to
			}
		}
		return out
	}
	for i := range model.Indexes {
		model.Indexes[i].Fields = renamed(model.Indexes[i].Fields)
		model.Indexes[i].Descending = renamed(model.Indexes[i].Descending)
		model.Indexes[i].Expressions = renameInExpressions(model.Indexes[i].Expressions, from, to)
	}
	for i := range model.Constraints {
		model.Constraints[i].Fields = renamed(model.Constraints[i].Fields)
		model.Constraints[i].Expressions = renameInExpressions(model.Constraints[i].Expressions, from, to)
	}
}

func renameInExpressions(expressions []string, from, to string) []string {
	if expressions == nil {
		return nil
	}
	out := make([]string, len(expressions))
	for i, expression := range expressions {
		out[i] = query.RenameIdentifier(expression, from, to)
	}
	return out
}

// RunPython runs a Go function inside the migration transaction. Backward
// undoes the data change when a migration is unapplied. Hints are advisory
// metadata for routers, and Elidable lets the squash optimizer drop the
// operation.
type RunPython struct {
	Forward  func(context.Context) error
	Backward func(context.Context) error
	Hints    map[string]any
	Elidable bool
}

// Noop is a RunPython Forward/Backward function that does nothing.
func Noop(context.Context) error { return nil }

func (op RunPython) Describe() string { return "RunPython" }

func (op RunPython) apply(*State) error {
	if op.Forward == nil {
		return fmt.Errorf("migrations: RunPython has no Forward function")
	}
	return nil
}

// RunSQL executes literal SQL. The SQL is trusted, generated by the developer.
type RunSQL struct {
	SQL string
	// ReverseSQL undoes SQL when the migration is unapplied.
	ReverseSQL string
}

func (op RunSQL) Describe() string { return "RunSQL" }

func (op RunSQL) apply(*State) error { return nil }

func modelByTable(state *State, table string) (*ModelState, error) {
	for _, model := range state.Models {
		if model.Table == table {
			return model, nil
		}
	}
	return nil, fmt.Errorf("migrations: table %s does not exist", table)
}

func modelByName(state *State, name string) (*ModelState, error) {
	if model, ok := state.Models[name]; ok {
		return model, nil
	}
	return nil, fmt.Errorf("migrations: model %s does not exist", name)
}

// Migration is one versioned set of operations.
type Migration struct {
	App          string
	Name         string
	Dependencies []Dependency
	Operations   []Operation
	Replaces     []string

	// Atomic controls whether the migration runs in one transaction. A nil
	// value keeps the default (atomic).
	Atomic *bool
}

var (
	registryMu sync.RWMutex
	registry   = make(map[string]*Migration)
)

func migrationKey(app, name string) string { return app + "." + name }

// Register adds a migration to the global registry. Generated migration files
// call it from an init function.
func Register(app, name string, operations []Operation, dependencies ...Dependency) {
	registerMigration(app, name, operations, nil, dependencies...)
}

// RegisterReplacing registers a squashed migration that replaces the given
// migration keys (app.name). Replaced migrations are hidden from All/ForApp.
func RegisterReplacing(app, name string, replaces []string, operations []Operation, dependencies ...Dependency) {
	registerMigration(app, name, operations, append([]string(nil), replaces...), dependencies...)
}

func registerMigration(app, name string, operations []Operation, replaces []string, dependencies ...Dependency) {
	key := migrationKey(app, name)
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[key]; exists {
		panic("migrations: duplicate migration " + key)
	}
	registry[key] = &Migration{
		App:          app,
		Name:         name,
		Dependencies: dependencies,
		Operations:   operations,
		Replaces:     replaces,
	}
}

// SetAtomic overrides the transaction mode of a registered migration.
func SetAtomic(app, name string, atomic bool) error {
	key := migrationKey(app, name)
	registryMu.Lock()
	defer registryMu.Unlock()
	migration, ok := registry[key]
	if !ok {
		return fmt.Errorf("migrations: migration %s does not exist", key)
	}
	value := atomic
	migration.Atomic = &value
	return nil
}

// All returns every registered migration sorted by app and name.
func All() []*Migration {
	registryMu.RLock()
	replaced := make(map[string]bool)
	for _, migration := range registry {
		for _, key := range migration.Replaces {
			replaced[key] = true
		}
	}
	out := make([]*Migration, 0, len(registry))
	for key, migration := range registry {
		if replaced[key] {
			continue
		}
		out = append(out, migration)
	}
	registryMu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].App != out[j].App {
			return out[i].App < out[j].App
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ForApp returns the migrations of one application.
func ForApp(app string) []*Migration {
	all := All()
	out := make([]*Migration, 0, len(all))
	for _, migration := range all {
		if migration.App == app {
			out = append(out, migration)
		}
	}
	return out
}

// StateFrom replays migrations into a schema state.
func StateFrom(migrations []*Migration) (*State, error) {
	state := NewState()
	for _, migration := range migrations {
		if err := state.Apply(migration.Operations); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
	}
	return state, nil
}
