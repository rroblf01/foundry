package orm

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// SchemaField is a serialisable description of one model column.
type SchemaField struct {
	Name           string
	Column         string
	Type           string
	SQLType        string
	PrimaryKey     bool
	Auto           bool
	Null           bool
	Blank          bool
	Unique         bool
	HasDefault     bool
	Default        any
	AutoNowAdd     bool
	AutoNow        bool
	MaxLength      int
	Choices        []Choice
	VerboseName    string
	HelpText       string
	Editable       bool
	UniqueForDate  string
	UniqueForMonth string
	UniqueForYear  string
	Generated      string
	UploadTo       string
	Extensions     []string
	MaxFileSize    int64
	MinWidth       int
	MinHeight      int
	MaxWidth       int
	MaxHeight      int

	// TargetTable and TargetColumn(s) describe a foreign key's target. Single
	// column relations use TargetColumn; composite targets fill TargetColumns.
	TargetTable   string
	TargetColumn  string
	TargetColumns []string
	OnDelete      string
	// Inherited marks a field copied from a multi-table parent; it is not a
	// column of the child table.
	Inherited bool
}

// SchemaModel is a serialisable description of a registered model.
type SchemaModel struct {
	Name                  string
	VerboseName           string
	VerboseNamePlural     string
	Table                 string
	AppLabel              string
	Fields                []SchemaField
	ManyToMany            []SchemaM2M
	PrimaryKey            []string
	UniqueTogether        [][]string
	Indexes               []SchemaIndex
	Constraints           []Constraint
	GetLatestBy           string
	Permissions           []Permission
	DefaultPermissions    []string
	DefaultPermissionsSet bool
	OrderWithRespectTo    string
	Unmanaged             bool
	DbTablespace          string
}

// SchemaM2M describes a many-to-many relation.
type SchemaM2M struct {
	Name         string
	TargetTable  string
	Through      string
	OwnerColumn  string
	TargetColumn string
}

// SchemaIndex is a serialisable index declaration (columns, not Go names).
type SchemaIndex struct {
	Name        string
	Fields      []string
	Expressions []string
	Unique      bool
	Condition   string
	Descending  []string
}

// Schema returns a snapshot of every registered model. Migration autodetection
// compares this snapshot with the state reconstructed from migration files.
func Schema() []SchemaModel {
	registryMu.RLock()
	metas := make([]*ModelMeta, 0, len(registry))
	for _, meta := range registry {
		metas = append(metas, meta)
	}
	registryMu.RUnlock()

	out := make([]SchemaModel, 0, len(metas))
	for _, meta := range metas {
		out = append(out, schemaFromMeta(meta))
	}
	return out
}

// SchemaFor returns the serialisable schema of a model type.
func SchemaFor[T any]() (SchemaModel, error) {
	meta, err := metaFor[T]()
	if err != nil {
		return SchemaModel{}, err
	}
	return schemaFromMeta(meta), nil
}

func schemaFromMeta(meta *ModelMeta) SchemaModel {
	model := SchemaModel{
		Name:                  meta.GoType.Name(),
		VerboseName:           meta.VerboseName,
		VerboseNamePlural:     meta.VerboseNamePlural,
		Table:                 meta.Table,
		AppLabel:              meta.AppLabel,
		UniqueTogether:        append([][]string(nil), meta.UniqueTogether...),
		Indexes:               schemaIndexes(meta.Indexes),
		Constraints:           schemaConstraints(meta.Constraints),
		GetLatestBy:           meta.GetLatestBy,
		Permissions:           append([]Permission(nil), meta.Permissions...),
		DefaultPermissions:    append([]string(nil), meta.DefaultPermissions...),
		DefaultPermissionsSet: meta.DefaultPermissionsSet,
		OrderWithRespectTo:    meta.OrderWithRespectTo,
		Unmanaged:             !meta.Managed || meta.Proxy,
		DbTablespace:          meta.DbTablespace,
	}
	if len(meta.PK) > 1 {
		model.PrimaryKey = meta.pkColumns()
	}
	if meta.Parent != nil && meta.ParentLink != nil && len(meta.Parent.PK) == 1 {
		parentPK := meta.Parent.PK[0]
		model.Fields = append(model.Fields, SchemaField{
			Name:         meta.ParentLink.GoName,
			Column:       meta.ParentLink.Column,
			Type:         "OneToOne",
			SQLType:      query.NormalizeRelationType(parentPK.SQLType),
			PrimaryKey:   true,
			Auto:         false,
			Editable:     false,
			TargetTable:  meta.Parent.Table,
			TargetColumn: parentPK.Column,
			OnDelete:     "CASCADE",
		})
	}
	for _, field := range meta.Fields {
		sf := schemaFieldFromWithPK(field, len(meta.PK) > 1)
		if field.Inherited {
			sf.Inherited = true
			sf.PrimaryKey = false
			if field.PrimaryKey {
				sf.Auto = true
			}
		}
		model.Fields = append(model.Fields, sf)
	}
	model.ManyToMany = schemaM2M(meta)
	return model
}

// schemaConstraints resolves foreign key targets, which may be registered
// after the model that declares them, into table and column names.
func schemaConstraints(constraints []Constraint) []Constraint {
	out := append([]Constraint(nil), constraints...)
	for i := range out {
		if out[i].To == "" {
			continue
		}
		label, name, qualified := strings.Cut(out[i].To, ".")
		if !qualified {
			label, name = "", out[i].To
		}
		target := modelMetaByName(name)
		if target == nil || qualified && target.AppLabel != label {
			continue
		}
		out[i].To = target.Table
		if len(out[i].ToFields) == 0 {
			out[i].ToFields = target.pkColumns()
			continue
		}
		columns := make([]string, len(out[i].ToFields))
		for j, fieldName := range out[i].ToFields {
			columns[j] = fieldName
			if field := target.FieldFor(fieldName); field != nil {
				columns[j] = field.Column
			}
		}
		out[i].ToFields = columns
	}
	return out
}

func schemaM2M(meta *ModelMeta) []SchemaM2M {
	out := make([]SchemaM2M, 0, len(meta.M2M))
	for _, field := range meta.M2M {
		target := ""
		if field.Target != nil {
			if targetMeta, ok := lookupMeta(field.Target); ok {
				target = targetMeta.Table
			} else {
				target = apps.DefaultLabel(field.Target.PkgPath()) + "_" + snakeCase(field.Target.Name())
			}
		}
		out = append(out, SchemaM2M{
			Name:         field.GoName,
			TargetTable:  target,
			Through:      field.Through,
			OwnerColumn:  field.OwnerColumn,
			TargetColumn: field.TargetColumn,
		})
	}
	return out
}

func schemaFieldFrom(field *Field) SchemaField {
	return schemaFieldFromWithPK(field, false)
}

func schemaFieldFromWithPK(field *Field, composite bool) SchemaField {
	out := SchemaField{
		Name:           field.GoName,
		Column:         field.Column,
		Type:           field.Type,
		SQLType:        field.SQLType,
		PrimaryKey:     field.PrimaryKey && !composite,
		Auto:           field.Auto,
		Null:           field.Null,
		Blank:          field.Blank,
		Unique:         field.Unique,
		HasDefault:     field.HasDefault,
		Default:        field.Default,
		AutoNowAdd:     field.AutoNowAdd,
		AutoNow:        field.AutoNow,
		MaxLength:      field.MaxLength,
		Choices:        append([]Choice(nil), field.Choices...),
		VerboseName:    field.VerboseName,
		HelpText:       field.HelpText,
		Editable:       field.Editable,
		UniqueForDate:  field.UniqueForDate,
		UniqueForMonth: field.UniqueForMonth,
		UniqueForYear:  field.UniqueForYear,
		Generated:      field.Generated,
		UploadTo:       field.UploadTo,
		Extensions:     append([]string(nil), field.Extensions...),
		MaxFileSize:    field.MaxFileSize,
		MinWidth:       field.MinWidth,
		MinHeight:      field.MinHeight,
		MaxWidth:       field.MaxWidth,
		MaxHeight:      field.MaxHeight,
	}
	if (field.Relation == ForeignKey || field.Relation == OneToOne) && field.Target != nil {
		out.OnDelete = field.OnDelete
		if target, ok := lookupMeta(field.Target); ok {
			out.TargetTable = target.Table
			if len(target.PK) == 1 {
				out.TargetColumn = target.PK[0].Column
				out.SQLType = query.NormalizeRelationType(target.PK[0].SQLType)
			} else if len(target.PK) > 1 {
				out.TargetColumns = append([]string(nil), target.pkColumns()...)
				out.SQLType = "text"
			}
		} else {
			out.TargetTable = apps.DefaultLabel(field.Target.PkgPath()) + "_" + snakeCase(field.Target.Name())
			out.TargetColumn = "id"
		}
	}
	return out
}

// SetDatabase installs a database handle for every ORM call and returns a
// function that restores the previous one. It is meant for tests, migrations
// and embedding Foundry into an existing process.
func SetDatabase(handle db.DB) func() {
	previous := dbOverride
	dbOverride = handle
	return func() { dbOverride = previous }
}

// SetDatabaseAlias injects a connection for one database alias. It is intended
// for tests and for custom multi-database wiring.
func SetDatabaseAlias(alias string, handle db.DB) func() {
	if alias == "" {
		alias = "default"
	}
	dbMu.Lock()
	previous, existed := dbAliasOverrides[alias]
	dbAliasOverrides[alias] = handle
	dbMu.Unlock()
	return func() {
		dbMu.Lock()
		if existed {
			dbAliasOverrides[alias] = previous
		} else {
			delete(dbAliasOverrides, alias)
		}
		dbMu.Unlock()
	}
}

// Connection returns the pool for a database alias, opening it on first use.
func Connection(ctx context.Context, alias string) (db.DB, error) {
	handle, err := database(ctx, alias)
	if err != nil {
		return nil, err
	}
	if pool, ok := handle.(db.DB); ok {
		return pool, nil
	}
	return nil, errs.ImproperlyConfigured("foundry: the active connection is a transaction, not a pool")
}

func schemaIndexes(indexes []Index) []SchemaIndex {
	out := make([]SchemaIndex, 0, len(indexes))
	for _, index := range indexes {
		out = append(out, SchemaIndex{
			Name:   index.Name,
			Fields: append([]string(nil), index.Fields...),
			Unique: index.Unique,

			Expressions: append([]string(nil), index.Expressions...),

			Condition:  index.Condition,
			Descending: append([]string(nil), index.Descending...),
		})
	}
	return out
}
