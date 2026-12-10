package orm

import (
	"context"

	"github.com/rroblf01/foundry/apps"
	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/errs"
)

// SchemaField is a serialisable description of one model column.
type SchemaField struct {
	Name       string
	Column     string
	Type       string
	SQLType    string
	PrimaryKey bool
	Auto       bool
	Null       bool
	Blank      bool
	Unique     bool
	HasDefault bool
	Default    any
	AutoNowAdd bool
	AutoNow    bool
	MaxLength  int

	// TargetTable and TargetColumn describe a foreign key's target.
	TargetTable  string
	TargetColumn string
	OnDelete     string
}

// SchemaModel is a serialisable description of a registered model.
type SchemaModel struct {
	Name           string
	Table          string
	AppLabel       string
	Fields         []SchemaField
	UniqueTogether [][]string
	Indexes        []SchemaIndex
}

// SchemaIndex is a serialisable index declaration (columns, not Go names).
type SchemaIndex struct {
	Name   string
	Fields []string
	Unique bool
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
		model := SchemaModel{
			Name:           meta.GoType.Name(),
			Table:          meta.Table,
			AppLabel:       meta.AppLabel,
			UniqueTogether: append([][]string(nil), meta.UniqueTogether...),
			Indexes:        schemaIndexes(meta.Indexes),
		}
		for _, field := range meta.Fields {
			model.Fields = append(model.Fields, schemaFieldFrom(field))
		}
		out = append(out, model)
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
		Name:           meta.GoType.Name(),
		Table:          meta.Table,
		AppLabel:       meta.AppLabel,
		UniqueTogether: append([][]string(nil), meta.UniqueTogether...),
		Indexes:        schemaIndexes(meta.Indexes),
	}
	for _, field := range meta.Fields {
		model.Fields = append(model.Fields, schemaFieldFrom(field))
	}
	return model
}

func schemaFieldFrom(field *Field) SchemaField {
	out := SchemaField{
		Name:       field.GoName,
		Column:     field.Column,
		Type:       field.Type,
		SQLType:    field.SQLType,
		PrimaryKey: field.PrimaryKey,
		Auto:       field.Auto,
		Null:       field.Null,
		Blank:      field.Blank,
		Unique:     field.Unique,
		HasDefault: field.HasDefault,
		Default:    field.Default,
		AutoNowAdd: field.AutoNowAdd,
		AutoNow:    field.AutoNow,
		MaxLength:  field.MaxLength,
	}
	if (field.Relation == ForeignKey || field.Relation == OneToOne) && field.Target != nil {
		out.OnDelete = field.OnDelete
		if target, ok := lookupMeta(field.Target); ok {
			out.TargetTable = target.Table
			out.TargetColumn = target.PK.Column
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
		})
	}
	return out
}
