package migrations

import (
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/orm"
)

// FieldFromSchema converts an ORM schema field into a migration field.
func FieldFromSchema(field orm.SchemaField) FieldDef {
	return FieldDef{
		Name:          field.Name,
		Column:        field.Column,
		Type:          field.Type,
		SQLType:       field.SQLType,
		PrimaryKey:    field.PrimaryKey,
		Auto:          field.Auto,
		Null:          field.Null,
		Unique:        field.Unique,
		HasDefault:    field.HasDefault,
		Default:       field.Default,
		AutoNowAdd:    field.AutoNowAdd,
		AutoNow:       field.AutoNow,
		MaxLength:     field.MaxLength,
		TargetTable:   field.TargetTable,
		TargetColumn:  field.TargetColumn,
		TargetColumns: append([]string(nil), field.TargetColumns...),
		OnDelete:      field.OnDelete,
		Generated:     field.Generated,
	}
}

// Detect compares the current models with the state reconstructed from
// migration files and returns the operations needed to catch up.
func Detect(current []orm.SchemaModel, state *State) []Operation {
	var operations []Operation

	currentByName := make(map[string]orm.SchemaModel, len(current))
	currentByTable := make(map[string]orm.SchemaModel, len(current))
	for _, model := range current {
		currentByName[model.Name] = model
		currentByTable[model.Table] = model
	}
	stateByName := make(map[string]*ModelState, len(state.Models))
	for _, model := range state.Models {
		stateByName[model.Name] = model
	}

	var added, removed, renamed, altered []orm.SchemaModel
	for name, model := range currentByName {
		old, ok := stateByName[name]
		if !ok {
			added = append(added, model)
			continue
		}
		if old.Table != model.Table {
			renamed = append(renamed, model)
		}
		if changed(old, model) {
			altered = append(altered, model)
		}
	}
	for name, model := range stateByName {
		if _, ok := currentByName[name]; !ok {
			removed = append(removed, orm.SchemaModel{Name: model.Name, Table: model.Table})
		}
	}

	sort.Slice(added, func(i, j int) bool { return added[i].Name < added[j].Name })
	sort.Slice(removed, func(i, j int) bool { return removed[i].Name < removed[j].Name })
	sort.Slice(renamed, func(i, j int) bool { return renamed[i].Name < renamed[j].Name })
	sort.Slice(altered, func(i, j int) bool { return altered[i].Name < altered[j].Name })

	// Foreign key constraints run last, once every table and column exists.
	var foreignKeys []Operation
	added = orderAddedModels(added)
	pendingTables := make(map[string]bool, len(added))
	for _, model := range added {
		pendingTables[model.Table] = true
	}
	// Foreign keys that close a cycle are added once every table exists.
	var deferred []Operation
	for _, model := range added {
		delete(pendingTables, model.Table)
		fields := fieldsFromSchema(model)
		fields = slices.DeleteFunc(fields, func(field FieldDef) bool {
			if !pendingTables[field.TargetTable] || field.PrimaryKey || partOfKey(model, field.Column) {
				return false
			}
			deferred = append(deferred, AddField{Model: model.Name, Field: field})
			return true
		})
		operations = append(operations, CreateModel{
			Name:           model.Name,
			Table:          model.Table,
			Fields:         fields,
			PrimaryKey:     append([]string(nil), model.PrimaryKey...),
			UniqueTogether: append([][]string(nil), model.UniqueTogether...),
			Indexes:        indexDefs(model.Indexes),
			Unmanaged:      model.Unmanaged,
		})
		if !model.Unmanaged && model.OrderWithRespectTo != "" {
			operations = append(operations, AlterOrderWithRespectTo{Model: model.Name, OrderWithRespectTo: model.OrderWithRespectTo})
		}
		if !model.Unmanaged {
			for _, constraint := range model.Constraints {
				add := AddConstraint{Model: model.Name, Constraint: constraintFromSchema(constraint)}
				if constraint.To != "" {
					foreignKeys = append(foreignKeys, add)
					continue
				}
				operations = append(operations, add)
			}
		}
		if options := modelOptions(model); len(options) > 0 {
			operations = append(operations, AlterModelOptions{Model: model.Name, Options: options})
		}
	}
	operations = append(operations, deferred...)
	for _, model := range renamed {
		operations = append(operations, RenameModel{
			From:     model.Name,
			To:       model.Name,
			NewTable: model.Table,
		})
	}
	for _, model := range altered {
		old := stateByName[model.Name]
		// Expression indexes that go away must do so before their columns:
		// MySQL refuses to drop a column they use.
		fields := fieldDiff(old, model)
		if slices.ContainsFunc(fields, func(op Operation) bool { _, removal := op.(RemoveField); return removal }) {
			operations = append(operations, dropExpressionIndexes(old, model)...)
		}
		operations = append(operations, fields...)
		if !reflect.DeepEqual(primaryColumnsFromState(old), primaryColumnsFromSchema(model)) {
			operations = append(operations, AlterPrimaryKey{
				Model:      model.Name,
				PrimaryKey: primaryColumnsFromSchema(model),
			})
		}
		if !sameUniqueTogether(old.UniqueTogether, model.UniqueTogether) {
			operations = append(operations, AlterUniqueTogether{
				Model:          model.Name,
				UniqueTogether: append([][]string(nil), model.UniqueTogether...),
			})
		}
	}
	// Index changes are detected for existing models; new models carry their
	// indexes in CreateModel.
	for _, model := range current {
		old, ok := stateByName[model.Name]
		if !ok {
			continue
		}
		operations = append(operations, indexDiff(old, model)...)
		if model.OrderWithRespectTo != "" && old.OrderWithRespectTo != model.OrderWithRespectTo {
			operations = append(operations, AlterOrderWithRespectTo{Model: model.Name, OrderWithRespectTo: model.OrderWithRespectTo})
		}
		for _, operation := range constraintDiff(old, model) {
			if add, ok := operation.(AddConstraint); ok {
				if _, isForeignKey := add.Constraint.(ForeignKeyConstraint); isForeignKey {
					foreignKeys = append(foreignKeys, add)
					continue
				}
			}
			operations = append(operations, operation)
		}
		options := modelOptions(model)
		if (len(options) > 0 || len(old.Options) > 0) && !reflect.DeepEqual(old.Options, options) {
			operations = append(operations, AlterModelOptions{Model: model.Name, Options: options})
		}
	}
	operations = append(operations, foreignKeys...)
	// Many-to-many join tables are separate operations so they can be created
	// after both referenced models exist and detected when relations change.
	joinModels := append([]orm.SchemaModel(nil), current...)
	sort.Slice(joinModels, func(i, j int) bool { return joinModels[i].Name < joinModels[j].Name })
	for _, model := range joinModels {
		desired := joinTableDefs(model, currentByTable)
		old := stateByName[model.Name]
		var previous []JoinTableDef
		if old != nil {
			previous = old.ManyToMany
		}
		oldByTable := make(map[string]JoinTableDef, len(previous))
		for _, def := range previous {
			oldByTable[def.Table] = def
		}
		desiredByTable := make(map[string]JoinTableDef, len(desired))
		// A relation whose models are the same but whose table or column names
		// changed (a confirmed model rename) is renamed, keeping its rows.
		renamedFrom := make(map[string]bool)
		for _, def := range desired {
			for _, existing := range previous {
				if existing.Name == def.Name && existing != def && renamedJoinTable(existing, def) {
					operations = append(operations, AlterJoinTable{Model: model.Name, From: existing.Table, JoinTable: def})
					renamedFrom[existing.Table] = true
					delete(oldByTable, existing.Table)
					oldByTable[def.Table] = def
				}
			}
			desiredByTable[def.Table] = def
			if existing, ok := oldByTable[def.Table]; ok && sameJoinTable(existing, def) {
				continue
			}
			if _, ok := oldByTable[def.Table]; ok {
				operations = append(operations, DeleteJoinTable{Model: model.Name, Table: def.Table})
			}
			operations = append(operations, CreateJoinTable{Model: model.Name, JoinTable: def})
		}
		for _, def := range previous {
			if _, ok := desiredByTable[def.Table]; !ok && !renamedFrom[def.Table] {
				operations = append(operations, DeleteJoinTable{Model: model.Name, Table: def.Table})
			}
		}
	}
	for _, model := range removed {
		old, ok := stateByName[model.Name]
		if ok {
			joins := append([]JoinTableDef(nil), old.ManyToMany...)
			sort.Slice(joins, func(i, j int) bool { return joins[i].Table < joins[j].Table })
			for _, def := range joins {
				operations = append(operations, DeleteJoinTable{Model: model.Name, Table: def.Table})
			}
		}
		operations = append(operations, DeleteModel{Name: model.Name})
	}
	return operations
}

// dropExpressionIndexes removes from the database, ahead of the other changes,
// the expression indexes and constraints the model no longer declares as they
// were. It updates old, so that they are not removed a second time.
func dropExpressionIndexes(old *ModelState, current orm.SchemaModel) []Operation {
	var operations []Operation
	indexes := make([]IndexDef, 0, len(old.Indexes))
	for _, index := range old.Indexes {
		if len(index.Expressions) > 0 && !slices.ContainsFunc(current.Indexes, func(next orm.SchemaIndex) bool {
			return next.Name == index.Name && sameIndex(index, next)
		}) {
			operations = append(operations, DeleteIndex{Table: old.Table, Name: index.Name})
			continue
		}
		indexes = append(indexes, index)
	}
	old.Indexes = indexes
	constraints := make([]ConstraintDef, 0, len(old.Constraints))
	for _, constraint := range old.Constraints {
		if len(constraint.Expressions) > 0 && !slices.ContainsFunc(current.Constraints, func(next orm.Constraint) bool {
			return next.Name == constraint.Name && sameConstraint(constraint, constraintFromSchema(next))
		}) {
			operations = append(operations, RemoveConstraint{Model: current.Name, Name: constraint.Name})
			continue
		}
		constraints = append(constraints, constraint)
	}
	old.Constraints = constraints
	return operations
}

// partOfKey reports whether the table definition itself needs the column.
func partOfKey(model orm.SchemaModel, column string) bool {
	for _, group := range model.UniqueTogether {
		if slices.Contains(group, column) {
			return true
		}
	}
	for _, index := range model.Indexes {
		// An expression may use any column.
		if slices.Contains(index.Fields, column) || len(index.Expressions) > 0 {
			return true
		}
	}
	return len(model.Constraints) > 0 || slices.Contains(model.PrimaryKey, column)
}

func primaryColumnsFromSchema(model orm.SchemaModel) []string {
	if len(model.PrimaryKey) > 0 {
		return append([]string(nil), model.PrimaryKey...)
	}
	for _, field := range model.Fields {
		if field.PrimaryKey {
			return []string{field.Column}
		}
	}
	return nil
}

func primaryColumnsFromState(model *ModelState) []string {
	if model == nil {
		return nil
	}
	if len(model.PrimaryKey) > 0 {
		return append([]string(nil), model.PrimaryKey...)
	}
	for _, field := range model.Fields {
		if field.PrimaryKey {
			return []string{field.Column}
		}
	}
	return nil
}

func fieldsFromSchema(model orm.SchemaModel) []FieldDef {
	fields := make([]FieldDef, 0, len(model.Fields))
	for _, field := range model.Fields {
		if field.Inherited {
			continue
		}
		fields = append(fields, FieldFromSchema(field))
	}
	return fields
}

func joinTableDefs(model orm.SchemaModel, all map[string]orm.SchemaModel) []JoinTableDef {
	out := make([]JoinTableDef, 0, len(model.ManyToMany))
	for _, relation := range model.ManyToMany {
		if relation.Through == "" || relation.OwnerColumn == "" || relation.TargetColumn == "" {
			continue
		}
		if _, isModel := all[relation.Through]; isModel {
			continue // explicit through model has its own CreateModel
		}
		ownerPK := primarySchemaField(model)
		targetModel, ok := all[relation.TargetTable]
		if !ok {
			targetModel = orm.SchemaModel{Table: relation.TargetTable}
		}
		targetPK := primarySchemaField(targetModel)
		def := JoinTableDef{
			Name:             relation.Name,
			Table:            relation.Through,
			OwnerTable:       model.Table,
			OwnerColumn:      relation.OwnerColumn,
			OwnerPrimaryKey:  ownerPK.Column,
			OwnerColumnType:  ownerPK.SQLType,
			TargetTable:      relation.TargetTable,
			TargetColumn:     relation.TargetColumn,
			TargetPrimaryKey: targetPK.Column,
			TargetColumnType: targetPK.SQLType,
		}
		if def.OwnerPrimaryKey == "" {
			def.OwnerPrimaryKey = "id"
		}
		if def.TargetPrimaryKey == "" {
			def.TargetPrimaryKey = "id"
		}
		if def.OwnerColumnType == "" {
			def.OwnerColumnType = "bigint"
		}
		if def.TargetColumnType == "" {
			def.TargetColumnType = "bigint"
		}
		out = append(out, def)
	}
	return out
}

func primarySchemaField(model orm.SchemaModel) orm.SchemaField {
	if len(model.PrimaryKey) == 1 {
		for _, field := range model.Fields {
			if field.Column == model.PrimaryKey[0] {
				return field
			}
		}
	}
	for _, field := range model.Fields {
		if field.PrimaryKey {
			return field
		}
	}
	for _, field := range model.Fields {
		if field.Name == "ID" {
			return field
		}
	}
	return orm.SchemaField{}
}

func sameJoinTable(a, b JoinTableDef) bool {
	return a == b
}

// renamedJoinTable reports whether b links the same models as a, so that only
// names differ.
func renamedJoinTable(a, b JoinTableDef) bool {
	a.Table, a.OwnerColumn, a.TargetColumn = b.Table, b.OwnerColumn, b.TargetColumn
	return a == b
}

func findJoinTable(defs []JoinTableDef, table string) (JoinTableDef, bool) {
	for _, def := range defs {
		if def.Table == table {
			return def, true
		}
	}
	return JoinTableDef{}, false
}

// orderAddedModels puts multi-table parents before their children.
func orderAddedModels(models []orm.SchemaModel) []orm.SchemaModel {
	if len(models) < 2 {
		return models
	}
	byTable := make(map[string]orm.SchemaModel, len(models))
	for _, model := range models {
		byTable[model.Table] = model
	}
	visited := make(map[string]bool, len(models))
	visiting := make(map[string]bool, len(models))
	out := make([]orm.SchemaModel, 0, len(models))
	var visit func(orm.SchemaModel)
	visit = func(model orm.SchemaModel) {
		if visited[model.Table] || visiting[model.Table] {
			return
		}
		visiting[model.Table] = true
		for _, field := range model.Fields {
			if field.Inherited || field.TargetTable == "" {
				continue
			}
			if parent, ok := byTable[field.TargetTable]; ok {
				visit(parent)
			}
		}
		visiting[model.Table] = false
		visited[model.Table] = true
		out = append(out, model)
	}
	for _, model := range models {
		visit(model)
	}
	return out
}

func changed(old *ModelState, current orm.SchemaModel) bool {
	if !reflect.DeepEqual(primaryColumnsFromState(old), primaryColumnsFromSchema(current)) {
		return true
	}
	if !sameUniqueTogether(old.UniqueTogether, current.UniqueTogether) {
		return true
	}
	return len(fieldDiff(old, current)) > 0
}

func fieldDiff(old *ModelState, current orm.SchemaModel) []Operation {
	var operations []Operation
	currentByName := make(map[string]orm.SchemaField, len(current.Fields))
	for _, field := range current.Fields {
		if field.Inherited {
			continue
		}
		currentByName[field.Name] = field
	}
	oldByName := make(map[string]FieldDef, len(old.Fields))
	for _, field := range old.Fields {
		oldByName[field.Name] = field
	}

	// Generated columns depend on the others: they are dropped before the rest
	// changes and added after it. A changed expression is a drop and an add, as
	// no database can alter it in place.
	var dropGenerated, addGenerated []Operation
	for _, field := range current.Fields {
		if field.Inherited {
			continue
		}
		def := FieldFromSchema(field)
		previous, ok := oldByName[field.Name]
		if !ok {
			if def.Generated != "" {
				addGenerated = append(addGenerated, AddField{Model: current.Name, Field: def})
			} else {
				operations = append(operations, AddField{Model: current.Name, Field: def})
			}
			continue
		}
		if (previous.Generated != "" || def.Generated != "") && !sameField(previous, def) {
			dropGenerated = append(dropGenerated, RemoveField{Model: current.Name, Field: field.Name})
			addGenerated = append(addGenerated, AddField{Model: current.Name, Field: def})
			continue
		}
		if !sameField(previous, def) {
			operations = append(operations, AlterField{Model: current.Name, Field: def})
		}
	}
	for _, field := range old.Fields {
		if _, ok := currentByName[field.Name]; !ok {
			if field.Column == "_order" && current.OrderWithRespectTo != "" {
				continue
			}
			removal := RemoveField{Model: current.Name, Field: field.Name}
			if field.Generated != "" {
				dropGenerated = append(dropGenerated, removal)
				continue
			}
			operations = append(operations, removal)
		}
	}
	operations = append(dropGenerated, operations...)
	operations = append(operations, addGenerated...)
	return operations
}

func sameUniqueTogether(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameField(a, b FieldDef) bool {
	return a.Column == b.Column &&
		sameFieldSQLType(a, b) &&
		a.Null == b.Null &&
		a.Unique == b.Unique &&
		a.Auto == b.Auto &&
		a.HasDefault == b.HasDefault &&
		sameDefault(a.Default, b.Default) &&
		a.TargetTable == b.TargetTable &&
		a.TargetColumn == b.TargetColumn &&
		reflect.DeepEqual(a.TargetColumns, b.TargetColumns) &&
		a.OnDelete == b.OnDelete &&
		a.Generated == b.Generated
}

// sameDefault compares default values regardless of the concrete Go type used
// to represent them. Generated migrations emit untyped literals such as
// `Default: 0` (decoded as int), while model schemas derive defaults from the
// field's Go type (for example int64 for BigIntegerField). Comparing those
// with reflect.DeepEqual would report a permanent difference and make
// makemigrations emit an AlterField on every run.
func sameFieldSQLType(a, b FieldDef) bool {
	if fieldIsRelation(a) && fieldIsRelation(b) {
		return strings.EqualFold(query.NormalizeRelationType(a.SQLType), query.NormalizeRelationType(b.SQLType))
	}
	return a.SQLType == b.SQLType
}

func sameDefault(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if aTime, ok := a.(time.Time); ok {
		bTime, ok := b.(time.Time)
		return ok && aTime.Equal(bTime)
	}
	if aNumber, ok := numericDefault(a); ok {
		bNumber, ok := numericDefault(b)
		return ok && aNumber.Cmp(bNumber) == 0
	}
	return reflect.DeepEqual(a, b)
}

// numericDefault returns a canonical rational representation of numeric
// defaults so int, int64, float32 and float64 values with the same numeric
// value compare equal.
func numericDefault(value any) (*big.Rat, bool) {
	rv := reflect.ValueOf(value)
	var literal string
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		literal = strconv.FormatInt(rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		literal = strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32:
		literal = strconv.FormatFloat(rv.Float(), 'g', -1, 32)
	case reflect.Float64:
		literal = strconv.FormatFloat(rv.Float(), 'g', -1, 64)
	default:
		return nil, false
	}
	number, ok := new(big.Rat).SetString(literal)
	return number, ok
}

func indexDefs(indexes []orm.SchemaIndex) []IndexDef {
	out := make([]IndexDef, 0, len(indexes))
	for _, index := range indexes {
		out = append(out, IndexDef{
			Name:       index.Name,
			Fields:     append([]string(nil), index.Fields...),
			Unique:     index.Unique,
			Condition:  index.Condition,
			Descending: append([]string(nil), index.Descending...),

			Expressions: append([]string(nil), index.Expressions...),
		})
	}
	return out
}

func indexDiff(old *ModelState, current orm.SchemaModel) []Operation {
	oldByName := make(map[string]IndexDef, len(old.Indexes))
	for _, index := range old.Indexes {
		oldByName[index.Name] = index
	}
	currentByName := make(map[string]orm.SchemaIndex, len(current.Indexes))
	for _, index := range current.Indexes {
		currentByName[index.Name] = index
	}

	var names []string
	for name := range currentByName {
		names = append(names, name)
	}
	for name := range oldByName {
		if _, exists := currentByName[name]; !exists {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	var operations []Operation
	for _, name := range names {
		currentIndex, inCurrent := currentByName[name]
		oldIndex, inOld := oldByName[name]
		switch {
		case inCurrent && !inOld:
			operations = append(operations, createIndexOp(current.Table, currentIndex))
		case !inCurrent && inOld:
			operations = append(operations, DeleteIndex{Table: current.Table, Name: name})
		case inCurrent && inOld:
			if !sameIndex(oldIndex, currentIndex) {
				operations = append(operations,
					DeleteIndex{Table: current.Table, Name: name},
					createIndexOp(current.Table, currentIndex))
			}
		}
	}
	return operations
}

func createIndexOp(table string, index orm.SchemaIndex) CreateIndex {
	return CreateIndex{
		Table: table, Name: index.Name, Unique: index.Unique,
		Fields:     append([]string(nil), index.Fields...),
		Condition:  index.Condition,
		Descending: append([]string(nil), index.Descending...),

		Expressions: append([]string(nil), index.Expressions...),
	}
}

func sameIndex(a IndexDef, b orm.SchemaIndex) bool {
	if a.Unique != b.Unique || len(a.Fields) != len(b.Fields) ||
		a.Condition != b.Condition || !slices.Equal(a.Descending, b.Descending) ||
		!slices.Equal(a.Expressions, b.Expressions) {
		return false
	}
	for i := range a.Fields {
		if a.Fields[i] != b.Fields[i] {
			return false
		}
	}
	return true
}

func constraintFromSchema(constraint orm.Constraint) Constraint {
	if constraint.To != "" {
		return ForeignKeyConstraint{
			Name: constraint.Name, Fields: append([]string(nil), constraint.Fields...), ToTable: constraint.To,
			ToColumns: append([]string(nil), constraint.ToFields...), OnDelete: query.NormalizeOnDelete(constraint.OnDelete),
		}
	}
	if constraint.Check != "" {
		return CheckConstraint{Name: constraint.Name, Check: constraint.Check}
	}
	return UniqueConstraint{
		Name: constraint.Name, Fields: append([]string(nil), constraint.Fields...), Condition: constraint.Condition,
		Expressions: append([]string(nil), constraint.Expressions...),
	}
}

func constraintDiff(old *ModelState, current orm.SchemaModel) []Operation {
	var operations []Operation
	oldByName := make(map[string]ConstraintDef, len(old.Constraints))
	for _, constraint := range old.Constraints {
		oldByName[constraint.Name] = constraint
	}
	currentNames := make(map[string]bool, len(current.Constraints))
	for _, constraint := range current.Constraints {
		currentNames[constraint.Name] = true
		existing, ok := oldByName[constraint.Name]
		definition := constraintFromSchema(constraint)
		if ok && sameConstraint(existing, definition) {
			continue
		}
		if ok {
			operations = append(operations, RemoveConstraint{Model: current.Name, Name: constraint.Name})
		}
		operations = append(operations, AddConstraint{Model: current.Name, Constraint: definition})
	}
	for _, constraint := range old.Constraints {
		if !currentNames[constraint.Name] {
			operations = append(operations, RemoveConstraint{Model: current.Name, Name: constraint.Name})
		}
	}
	return operations
}

func sameConstraint(existing ConstraintDef, constraint Constraint) bool {
	switch typed := constraint.(type) {
	case CheckConstraint:
		return existing.Type == "check" && existing.Check == typed.Check
	case UniqueConstraint:
		return existing.Type == "unique" && slices.Equal(existing.Fields, typed.Fields) &&
			existing.Condition == typed.Condition && slices.Equal(existing.Expressions, typed.Expressions)
	case ForeignKeyConstraint:
		return existing.Type == "foreignkey" && reflect.DeepEqual(existing.Fields, typed.Fields) &&
			existing.ToTable == typed.ToTable && reflect.DeepEqual(existing.ToColumns, typed.ToColumns) &&
			existing.OnDelete == typed.OnDelete
	}
	return false
}

func modelOptions(model orm.SchemaModel) map[string]any {
	options := make(map[string]any)
	if model.GetLatestBy != "" {
		options["get_latest_by"] = model.GetLatestBy
	}
	if len(model.Permissions) > 0 {
		values := make([]map[string]string, 0, len(model.Permissions))
		for _, permission := range model.Permissions {
			values = append(values, map[string]string{"codename": permission.Codename, "name": permission.Name})
		}
		options["permissions"] = values
	}
	if model.DefaultPermissionsSet {
		options["default_permissions"] = append([]string(nil), model.DefaultPermissions...)
	}
	if model.Unmanaged {
		options["managed"] = false
	}
	if model.DbTablespace != "" {
		options["db_tablespace"] = model.DbTablespace
	}
	return options
}
