package orm

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Meta customises a model's database mapping. A model may declare it with a
// Meta method, mirroring Django's class Meta:
//
//	func (Post) Meta() foundry.Meta {
//		return foundry.Meta{Ordering: []string{"-created"}}
//	}
type Meta struct {
	// TableName overrides the default "app_label_model_name" table.
	TableName string

	// Ordering is the default ordering, with "-" for descending.
	Ordering []string

	// VerboseName is the human readable name used by the admin.
	VerboseName string

	// VerboseNamePlural is the plural used by the admin, like Django's
	// verbose_name_plural. It defaults to VerboseName plus "s".
	VerboseNamePlural string

	// AppLabel overrides the label derived from the package path.
	AppLabel string

	// UniqueTogether lists groups of field names that must be unique
	// together, like Django's Meta.unique_together.
	UniqueTogether [][]string

	// Indexes declares database indexes. Field names refer to Go fields.
	Indexes []Index

	// PrimaryKey declares a composite primary key from Go field names. When
	// empty, a field tagged primary_key is used, falling back to the
	// automatic embedded Model.ID.
	PrimaryKey []string

	// NaturalKey lists scalar Go fields that uniquely identify a row for
	// fixtures and external references.
	NaturalKey []string

	// Validators maps Go field names to validators run by orm.Validate and
	// ModelForm.
	Validators map[string][]Validator

	// Constraints declares check and unique database constraints.
	Constraints []Constraint

	// GetLatestBy names the default field used by Latest/Earliest.
	GetLatestBy string

	// Permissions adds custom permission codenames/names.
	Permissions []Permission

	// DefaultPermissions selects the default permission codenames. Nil means
	// the standard add/change/delete/view set; an empty non-nil slice disables
	// them.
	DefaultPermissions []string

	// OrderWithRespectTo names a relation field used for explicit ordering.
	OrderWithRespectTo string

	// Managed controls whether migrations create the table. Nil means true.
	Managed *bool

	// DbTablespace records the PostgreSQL tablespace name.
	DbTablespace string

	// ProxyOf names another model whose table this model shares. Proxy
	// models do not create their own tables.
	ProxyOf string
}

// Constraint is a check, unique or multi-column foreign key database
// constraint. Fields contain Go field names in Meta and column names in
// ModelMeta/SchemaModel.
type Constraint struct {
	Name   string
	Check  string
	Fields []string
	// Condition restricts a unique constraint to the rows matching this SQL
	// expression, like Django's UniqueConstraint(condition=Q(...)). It is
	// written by the developer and must not contain user input.
	Condition string
	// Expressions makes a unique constraint over SQL expressions, like
	// Django's UniqueConstraint(Lower("name"), ...), instead of Fields. They
	// use column names and must not contain user input.
	Expressions []string

	// To makes Fields a (composite) foreign key referencing another model,
	// given by name ("Order"), or a table name that no model declares.
	To string
	// ToFields are the referenced fields, matching Fields one to one. They
	// default to the primary key of To.
	ToFields []string
	// OnDelete is CASCADE, PROTECT, RESTRICT, SET_NULL or DO_NOTHING
	// (default).
	OnDelete string
	// Accessor names the relation of a foreign key constraint, so that filters,
	// ordering and grouping can follow it ("order__total") and LoadRelated can
	// load it.
	Accessor string
}

// Permission describes a custom permission.
type Permission struct {
	Codename string
	Name     string
}

// Validator checks a field value.
type Validator func(value any) error

// Index is a database index declaration.
type Index struct {
	// Name overrides the generated index name.
	Name string

	// Fields are Go field names; a "-" prefix indexes it in descending order.
	Fields []string

	// Expressions indexes SQL expressions instead of Fields, like Django's
	// Index(Lower("name"), name=...). They use column names, may end in DESC
	// and must not contain user input. A named index is required.
	Expressions []string

	// Unique makes the index unique.
	Unique bool

	// Condition makes a partial index over the rows matching this SQL
	// expression (PostgreSQL and SQLite). It must not contain user input.
	Condition string

	// Descending lists the columns indexed in descending order. It is filled
	// from the "-" prefixes of Fields.
	Descending []string
}

// Field is the metadata of one database column.
type Field struct {
	GoName     string
	Column     string
	Type       string
	SQLType    string
	Index      []int
	GoType     reflect.Type
	PrimaryKey bool
	Auto       bool
	Null       bool
	Unique     bool
	Blank      bool
	HasDefault bool
	Default    any
	DefaultNow bool
	AutoNowAdd bool
	AutoNow    bool
	MaxLength  int
	IndexDB    bool

	// Generated is the SQL expression of a column the database computes, like
	// Django's GeneratedField. Such a field is read-only.
	Generated string

	Choices        []Choice
	VerboseName    string
	HelpText       string
	Editable       bool
	UniqueForDate  string
	UniqueForMonth string
	UniqueForYear  string
	Validators     []Validator
	UploadTo       string
	Extensions     []string
	MaxFileSize    int64
	MinWidth       int
	MinHeight      int
	MaxWidth       int
	MaxHeight      int

	// Relation is empty for scalar columns, or ForeignKey, OneToOne or
	// ManyToMany.
	Relation string

	// Target is the related model type.
	Target reflect.Type

	// OnDelete and RelatedName come from the relation tag.
	OnDelete    string
	RelatedName string

	// Through, OwnerColumn and TargetColumn describe a many-to-many join
	// table.
	Through      string
	OwnerColumn  string
	TargetColumn string

	// Table is the physical table holding this field's column (parent table
	// for inherited multi-table fields) and Inherited marks fields copied
	// from an embedded parent model.
	Table     string
	Inherited bool
}

// GetChoices returns a copy of the field's choices.
func (f *Field) GetChoices() []Choice {
	return append([]Choice(nil), f.Choices...)
}

// ModelMeta is the compiled description of a model struct.
type ModelMeta struct {
	GoType                reflect.Type
	Table                 string
	AppLabel              string
	VerboseName           string
	VerboseNamePlural     string
	Fields                []*Field
	M2M                   []*Field
	PK                    []*Field
	Ordering              []string
	UniqueTogether        [][]string
	Indexes               []Index
	NaturalKey            []string
	Constraints           []Constraint
	GetLatestBy           string
	Permissions           []Permission
	DefaultPermissions    []string
	DefaultPermissionsSet bool
	OrderWithRespectTo    string
	Managed               bool
	DbTablespace          string
	Proxy                 bool

	// Multi-table inheritance: Parent is the embedded concrete parent model,
	// ParentIndex is the index path to the embedded parent struct and
	// ParentLink is the synthetic primary-key/link column stored on the child
	// table.
	Parent      *ModelMeta
	ParentIndex []int
	ParentLink  *Field

	modelIndex  []int
	modelOffset uintptr

	byGoName map[string]*Field
	byColumn map[string]*Field

	scanPlans sync.Map // string -> *scanPlan
}

var (
	registryMu sync.RWMutex
	registry   = make(map[reflect.Type]*ModelMeta)
)

// Register compiles the metadata of a model and adds it to the global
// registry. It panics on error, which makes mistakes in init functions fail
// immediately:
//
//	func init() {
//		foundry.Register[Post]()
//	}
func Register[T any]() {
	if err := TryRegister[T](); err != nil {
		panic(err)
	}
}

// TryRegister is Register without the panic.
func TryRegister[T any]() error {
	if err := registerType(reflect.TypeOf((*T)(nil)).Elem()); err != nil {
		return err
	}
	registerOps[T]()
	return nil
}

func registerType(t reflect.Type) error {
	if _, ok := lookupMeta(t); ok {
		return nil
	}
	meta, err := buildMeta(t)
	if err != nil {
		return err
	}
	registryMu.Lock()
	registry[t] = meta
	registryMu.Unlock()
	return nil
}

// metaForType returns the metadata of a model type known only at runtime,
// registering it on first use. It powers relations.
func metaForType(t reflect.Type) (*ModelMeta, error) {
	if meta, ok := lookupMeta(t); ok {
		return meta, nil
	}
	if err := registerType(t); err != nil {
		return nil, err
	}
	meta, ok := lookupMeta(t)
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: model %s could not be registered", t)
	}
	return meta, nil
}

func modelMetaByName(name string) *ModelMeta {
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, meta := range registry {
		if meta.GoType.Name() == name {
			return meta
		}
	}
	return nil
}

func lookupMeta(t reflect.Type) (*ModelMeta, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	meta, ok := registry[t]
	return meta, ok
}

// metaFor returns the metadata of T, registering it on first use.
func metaFor[T any]() (*ModelMeta, error) {
	t := reflect.TypeOf((*T)(nil)).Elem()
	if meta, ok := lookupMeta(t); ok {
		return meta, nil
	}
	if err := TryRegister[T](); err != nil {
		return nil, err
	}
	meta, ok := lookupMeta(t)
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: model %s could not be registered", t)
	}
	return meta, nil
}

type embeddedField struct {
	field reflect.StructField
	index []int
}

func collectFields(t reflect.Type, prefix []int, out *[]embeddedField) error {
	return collectFieldsSkipping(t, prefix, out, -1)
}

func collectFieldsSkipping(t reflect.Type, prefix []int, out *[]embeddedField, skipTop int) error {
	modelType := reflect.TypeOf(Model{})
	for i := 0; i < t.NumField(); i++ {
		if len(prefix) == 0 && i == skipTop {
			continue
		}
		field := t.Field(i)
		if field.Anonymous && field.Type == modelType {
			continue
		}
		tag := field.Tag.Get("foundry")
		if field.Anonymous && tag == "" && field.Type.Kind() == reflect.Struct {
			if err := collectFieldsSkipping(field.Type, append(append([]int(nil), prefix...), i), out, -1); err != nil {
				return err
			}
			continue
		}
		if field.PkgPath != "" {
			continue
		}
		if tag == "-" {
			continue
		}
		*out = append(*out, embeddedField{
			field: field,
			index: append(append([]int(nil), prefix...), i),
		})
	}
	return nil
}

// hasEmbeddedModel reports whether t is a model struct: either it embeds
// Model directly or embeds a concrete parent model that does.
func hasEmbeddedModel(t reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	modelType := reflect.TypeOf(Model{})
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type == modelType {
			return true
		}
		if f.Anonymous && f.Tag.Get("foundry") == "" && f.Type.Kind() == reflect.Struct && f.Type != modelType {
			if hasEmbeddedModel(f.Type) {
				return true
			}
		}
	}
	return false
}

func buildMeta(t reflect.Type) (*ModelMeta, error) {
	if t.Kind() != reflect.Struct {
		return nil, errs.ImproperlyConfigured("foundry: model %s must be a struct", t)
	}
	modelType := reflect.TypeOf(Model{})
	idIndex := -1
	for i := 0; i < modelType.NumField(); i++ {
		if modelType.Field(i).Name == "ID" {
			idIndex = i
			break
		}
	}
	if idIndex < 0 {
		return nil, errs.ImproperlyConfigured("foundry: internal Model has no ID field")
	}

	modelFieldIndex := -1
	var modelField reflect.StructField
	parentIndex := -1
	var parentMeta *ModelMeta
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type == modelType {
			modelFieldIndex = i
			modelField = f
			break
		}
		if f.Anonymous && f.Tag.Get("foundry") == "" &&
			f.Type.Kind() == reflect.Struct && f.Type != modelType && hasEmbeddedModel(f.Type) {
			if parentMeta != nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s embeds more than one model parent", t.Name())
			}
			parentIndex = i
			parent, err := metaForType(f.Type)
			if err != nil {
				return nil, err
			}
			parentMeta = parent
		}
	}
	if modelFieldIndex < 0 && parentMeta == nil {
		return nil, errs.ImproperlyConfigured(
			"foundry: model %s must embed foundry.Model", t)
	}
	modelIndex := append([]int(nil), modelField.Index...)
	modelOffset := modelField.Offset
	if parentMeta != nil {
		parentField := t.Field(parentIndex)
		modelIndex = append([]int{parentIndex}, parentMeta.modelIndex...)
		modelOffset = parentField.Offset + parentMeta.modelOffset
	}

	options := modelOptions(t)
	meta := &ModelMeta{
		GoType:                t,
		VerboseName:           options.VerboseName,
		VerboseNamePlural:     options.VerboseNamePlural,
		Ordering:              options.Ordering,
		UniqueTogether:        append([][]string(nil), options.UniqueTogether...),
		GetLatestBy:           options.GetLatestBy,
		Permissions:           append([]Permission(nil), options.Permissions...),
		OrderWithRespectTo:    options.OrderWithRespectTo,
		DefaultPermissions:    append([]string(nil), options.DefaultPermissions...),
		DefaultPermissionsSet: options.DefaultPermissions != nil,
		Managed:               true,
		DbTablespace:          options.DbTablespace,
		Proxy:                 options.ProxyOf != "",
		Parent:                parentMeta,
		modelIndex:            modelIndex,
		modelOffset:           modelOffset,
		byGoName:              make(map[string]*Field),
		byColumn:              make(map[string]*Field),
	}
	if parentMeta != nil {
		meta.ParentIndex = []int{parentIndex}
	}

	label := options.AppLabel
	if label == "" {
		label = apps.DefaultLabel(t.PkgPath())
	}
	meta.AppLabel = label
	meta.Table = options.TableName
	if meta.Table == "" {
		meta.Table = label + "_" + snakeCase(t.Name())
	}
	if options.ProxyOf != "" {
		registryMu.RLock()
		var base *ModelMeta
		for _, candidate := range registry {
			if candidate.GoType.Name() == options.ProxyOf {
				base = candidate
				break
			}
		}
		registryMu.RUnlock()
		if base == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s ProxyOf references unknown model %q", t.Name(), options.ProxyOf)
		}
		meta.Table = base.Table
	}

	var inheritedPK *Field
	if parentMeta != nil {
		if len(parentMeta.PK) != 1 || parentMeta.ParentLink != nil && len(parentMeta.PK) > 1 {
			// Chains of single-integer/single-column parents are supported.
		}
		for _, parentField := range parentMeta.Fields {
			copied := *parentField
			copied.Index = append(append([]int(nil), parentIndex), parentField.Index...)
			copied.Inherited = true
			copied.Table = parentField.Table
			if copied.Table == "" {
				copied.Table = parentMeta.Table
			}
			copied.Choices = append([]Choice(nil), parentField.Choices...)
			copied.Validators = append([]Validator(nil), parentField.Validators...)
			if _, exists := meta.byGoName[copied.GoName]; exists {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s inherits duplicate field %q", t.Name(), copied.GoName)
			}
			if _, exists := meta.byColumn[copied.Column]; exists {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s inherits duplicate column %q", t.Name(), copied.Column)
			}
			meta.Fields = append(meta.Fields, &copied)
			meta.byGoName[copied.GoName] = &copied
			meta.byColumn[copied.Column] = &copied
			if parentField.PrimaryKey {
				inheritedPK = &copied
			}
		}
		if len(parentMeta.PK) != 1 {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s multi-table parent %s must have a single primary key", t.Name(), parentMeta.GoType.Name())
		}
		parentPK := parentMeta.PK[0]
		linkColumn := snakeCase(parentMeta.GoType.Name()) + "_ptr_id"
		meta.ParentLink = &Field{
			GoName:     parentMeta.GoType.Name() + "Ptr",
			Column:     linkColumn,
			Type:       OneToOne,
			SQLType:    parentPK.SQLType,
			GoType:     parentPK.GoType,
			PrimaryKey: true,
			Null:       false,
			Unique:     true,
			Editable:   false,
			Relation:   OneToOne,
			Target:     parentMeta.GoType,
			OnDelete:   "CASCADE",
			Table:      meta.Table,
		}
	}
	defaultPK := &Field{
		GoName:     "ID",
		Column:     "id",
		Type:       BigAutoField,
		SQLType:    "bigserial",
		Index:      append(append([]int(nil), modelField.Index...), idIndex),
		GoType:     reflect.TypeOf(int64(0)),
		PrimaryKey: true,
		Auto:       true,
		Editable:   false,
	}
	if parentMeta != nil && len(modelField.Index) == 0 && parentIndex >= 0 {
		defaultPK.Index = append(append([]int(nil), parentIndex), parentMeta.modelIndex...)
		defaultPK.Index = append(defaultPK.Index, idIndex)
	}
	var taggedPK *Field
	var embedded []embeddedField
	if err := collectFieldsSkipping(t, nil, &embedded, parentIndex); err != nil {
		return nil, err
	}

	for _, ref := range embedded {
		structField := ref.field
		index := ref.index
		tag := structField.Tag.Get("foundry")
		if tag == "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: field %s.%s has no foundry tag (use `foundry:\"-\"` to ignore it)",
				t.Name(), structField.Name)
		}
		opts, err := parseTag(tag)
		if err != nil {
			return nil, fmt.Errorf("foundry: %s.%s: %w", t.Name(), structField.Name, err)
		}
		if opts.typ == ForeignKey || opts.typ == OneToOne {
			if opts.primaryKey {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s cannot be both a relation and a primary key", t.Name(), structField.Name)
			}
			target, ok := foreignKeyTarget(structField.Type)
			if !ok {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s must have type foundry.FK[T]", t.Name(), structField.Name)
			}
			if opts.onDelete == "" {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s requires on_delete", t.Name(), structField.Name)
			}
			if !validOnDelete(opts.onDelete) {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s has invalid on_delete %q", t.Name(), structField.Name, opts.onDelete)
			}
			field := &Field{
				GoName:         structField.Name,
				Column:         opts.column,
				Type:           opts.typ,
				SQLType:        "bigint",
				Index:          index,
				GoType:         structField.Type,
				Null:           opts.null,
				Unique:         opts.unique || opts.typ == OneToOne,
				Relation:       opts.typ,
				Target:         target,
				OnDelete:       opts.onDelete,
				RelatedName:    opts.relatedName,
				IndexDB:        opts.indexDB,
				Choices:        append([]Choice(nil), opts.choices...),
				VerboseName:    opts.verboseName,
				HelpText:       opts.helpText,
				Editable:       opts.editable,
				UniqueForDate:  opts.uniqueForDate,
				UniqueForMonth: opts.uniqueForMonth,
				UniqueForYear:  opts.uniqueForYear,
				UploadTo:       opts.uploadTo,
				Extensions:     append([]string(nil), opts.extensions...),
				MaxFileSize:    opts.maxSize,
				MinWidth:       opts.minWidth,
				MinHeight:      opts.minHeight,
				MaxWidth:       opts.maxWidth,
				MaxHeight:      opts.maxHeight,
			}
			if field.Column == "" {
				field.Column = snakeCase(structField.Name) + "_id"
			}
			if _, exists := meta.byColumn[field.Column]; exists {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s uses duplicate column %q", t.Name(), structField.Name, field.Column)
			}
			if _, exists := meta.byGoName[field.GoName]; exists {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s declares duplicate field %q", t.Name(), field.GoName)
			}
			meta.Fields = append(meta.Fields, field)
			meta.byGoName[field.GoName] = field
			meta.byColumn[field.Column] = field
			continue
		}
		if opts.typ == ManyToMany {
			if opts.primaryKey {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s cannot be both a relation and a primary key", t.Name(), structField.Name)
			}
			target, ok := manyToManyTarget(structField.Type)
			if !ok {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s must have type foundry.M2M[T]", t.Name(), structField.Name)
			}
			field := &Field{
				GoName:         structField.Name,
				Column:         opts.column,
				Type:           ManyToMany,
				Index:          index,
				GoType:         structField.Type,
				Relation:       ManyToMany,
				Target:         target,
				RelatedName:    opts.relatedName,
				VerboseName:    opts.verboseName,
				HelpText:       opts.helpText,
				Editable:       opts.editable,
				UniqueForDate:  opts.uniqueForDate,
				UniqueForMonth: opts.uniqueForMonth,
				UniqueForYear:  opts.uniqueForYear,
				UploadTo:       opts.uploadTo,
				Extensions:     append([]string(nil), opts.extensions...),
				MaxFileSize:    opts.maxSize,
				MinWidth:       opts.minWidth,
				MinHeight:      opts.minHeight,
				MaxWidth:       opts.maxWidth,
				MaxHeight:      opts.maxHeight,
			}
			if field.Column == "" {
				field.Column = snakeCase(structField.Name)
			}
			if _, exists := meta.byGoName[field.GoName]; exists {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s declares duplicate field %q", t.Name(), field.GoName)
			}
			if opts.through != "" {
				throughMeta := modelMetaByName(opts.through)
				if throughMeta == nil {
					return nil, errs.ImproperlyConfigured(
						"foundry: %s.%s through model %q is not registered", t.Name(), structField.Name, opts.through)
				}
				for _, throughField := range throughMeta.Fields {
					if throughField.Relation != ForeignKey && throughField.Relation != OneToOne {
						continue
					}
					if throughField.Target == t {
						field.OwnerColumn = throughField.Column
					}
					if throughField.Target == target {
						field.TargetColumn = throughField.Column
					}
				}
				if field.OwnerColumn == "" || field.TargetColumn == "" {
					return nil, errs.ImproperlyConfigured(
						"foundry: %s.%s through model %q needs foreign keys to both models",
						t.Name(), structField.Name, opts.through)
				}
				field.Through = throughMeta.Table
			} else {
				field.Through = meta.Table + "_" + field.Column
				field.OwnerColumn = snakeCase(t.Name()) + "_id"
				field.TargetColumn = snakeCase(target.Name()) + "_id"
			}
			meta.M2M = append(meta.M2M, field)
			meta.byGoName[field.GoName] = field
			continue
		}
		if err := validateGoType(opts, structField.Type); err != nil {
			return nil, fmt.Errorf("foundry: %s.%s: %w", t.Name(), structField.Name, err)
		}
		sqlType, err := sqlTypeFor(opts)
		if err != nil {
			return nil, fmt.Errorf("foundry: %s.%s: %w", t.Name(), structField.Name, err)
		}
		def, err := defaultValue(opts, structField.Type)
		if err != nil {
			return nil, fmt.Errorf("foundry: %s.%s: %w", t.Name(), structField.Name, err)
		}
		if opts.primaryKey && (opts.null || structField.Type.Kind() == reflect.Pointer) {
			return nil, errs.ImproperlyConfigured(
				"foundry: primary key %s.%s cannot be null", t.Name(), structField.Name)
		}
		field := &Field{
			GoName:         structField.Name,
			Column:         opts.column,
			Type:           opts.typ,
			SQLType:        sqlType,
			Index:          index,
			GoType:         structField.Type,
			PrimaryKey:     opts.primaryKey,
			Auto:           opts.primaryKey && (opts.typ == AutoField || opts.typ == BigAutoField),
			Null:           opts.null || structField.Type.Kind() == reflect.Pointer,
			Unique:         opts.unique,
			Blank:          opts.blank,
			HasDefault:     opts.hasDefault,
			Default:        def,
			DefaultNow:     opts.defaultNow,
			AutoNowAdd:     opts.autoNowAdd,
			AutoNow:        opts.autoNow,
			MaxLength:      opts.maxLength,
			IndexDB:        opts.indexDB,
			Choices:        append([]Choice(nil), opts.choices...),
			VerboseName:    opts.verboseName,
			HelpText:       opts.helpText,
			Editable:       opts.editable,
			UniqueForDate:  opts.uniqueForDate,
			UniqueForMonth: opts.uniqueForMonth,
			UniqueForYear:  opts.uniqueForYear,
			UploadTo:       opts.uploadTo,
			Extensions:     append([]string(nil), opts.extensions...),
			MaxFileSize:    opts.maxSize,
			MinWidth:       opts.minWidth,
			MinHeight:      opts.minHeight,
			MaxWidth:       opts.maxWidth,
			MaxHeight:      opts.maxHeight,
		}
		if field.Column == "" {
			field.Column = snakeCase(structField.Name)
		}
		if opts.generated != "" {
			if opts.primaryKey || opts.hasDefault || opts.autoNow || opts.autoNowAdd {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s: a generated column takes no primary_key, default or auto_now",
					t.Name(), structField.Name)
			}
			field.Generated = opts.generated
			field.Editable, field.Blank, field.Null = false, true, true
		}
		if _, exists := meta.byColumn[field.Column]; exists {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s.%s uses duplicate column %q", t.Name(), structField.Name, field.Column)
		}
		if _, exists := meta.byGoName[field.GoName]; exists {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s declares duplicate field %q", t.Name(), field.GoName)
		}
		if opts.primaryKey {
			if taggedPK != nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s declares more than one primary_key field", t.Name())
			}
			taggedPK = field
		}
		meta.Fields = append(meta.Fields, field)
		meta.byGoName[field.GoName] = field
		meta.byColumn[field.Column] = field
	}
	for _, field := range meta.Fields {
		for _, reference := range []string{field.UniqueForDate, field.UniqueForMonth, field.UniqueForYear} {
			if reference == "" {
				continue
			}
			dateField := meta.FieldFor(reference)
			if dateField == nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s unique_for references unknown field %q", t.Name(), field.GoName, reference)
			}
			if dateField.Type != DateField && dateField.Type != DateTimeField {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s.%s unique_for field %q is not a date", t.Name(), field.GoName, reference)
			}
		}
	}
	for name, validators := range options.Validators {
		field := meta.FieldFor(name)
		if field == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Meta.Validators", t.Name(), name)
		}
		field.Validators = append([]Validator(nil), validators...)
	}
	switch {
	case len(options.PrimaryKey) > 0 && taggedPK != nil:
		return nil, errs.ImproperlyConfigured(
			"foundry: %s cannot combine Meta.PrimaryKey with a primary_key tag", t.Name())
	case len(options.PrimaryKey) > 0:
		for _, name := range options.PrimaryKey {
			field := meta.FieldFor(name)
			if field == nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s has no field %q in Meta.PrimaryKey", t.Name(), name)
			}
			if field.Relation != "" {
				return nil, errs.ImproperlyConfigured(
					"foundry: Meta.PrimaryKey cannot use relation %q", name)
			}
			if field.PrimaryKey {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s field %q is already a primary key", t.Name(), name)
			}
			field.PrimaryKey = true
			field.Auto = false
			meta.PK = append(meta.PK, field)
		}
	case taggedPK != nil:
		meta.PK = []*Field{taggedPK}
	case parentMeta != nil:
		if len(options.PrimaryKey) > 0 {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s cannot combine Meta.PrimaryKey with a multi-table parent", t.Name())
		}
		if inheritedPK == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s parent %s has no primary key field", t.Name(), parentMeta.GoType.Name())
		}
		meta.PK = []*Field{inheritedPK}
	default:
		meta.Fields = append([]*Field{defaultPK}, meta.Fields...)
		meta.byGoName[defaultPK.GoName] = defaultPK
		meta.byColumn[defaultPK.Column] = defaultPK
		meta.PK = []*Field{defaultPK}
	}
	// Assign physical owner tables to concrete fields.
	for _, field := range meta.Fields {
		if field.Table == "" {
			field.Table = meta.Table
		}
	}
	if meta.ParentLink != nil {
		meta.byColumn[meta.ParentLink.Column] = meta.ParentLink
	}
	for _, name := range meta.Ordering {
		trimmed := strings.TrimPrefix(name, "-")
		if meta.FieldFor(trimmed) == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Meta.Ordering", t.Name(), trimmed)
		}
	}
	for _, index := range options.Indexes {
		if len(index.Expressions) > 0 {
			if index.Name == "" || len(index.Fields) > 0 {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s: an index with Expressions needs a Name and no Fields", t.Name())
			}
			meta.Indexes = append(meta.Indexes, Index{
				Name:        index.Name,
				Expressions: append([]string(nil), index.Expressions...),
				Unique:      index.Unique,
				Condition:   index.Condition,
			})
			continue
		}
		if len(index.Fields) == 0 {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s declares an index without fields", t.Name())
		}
		columns := make([]string, 0, len(index.Fields))
		var descending []string
		for _, name := range index.Fields {
			name, desc := strings.CutPrefix(name, "-")
			field := meta.FieldFor(name)
			if field == nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s has no field %q in Meta.Indexes", t.Name(), name)
			}
			columns = append(columns, field.Column)
			if desc {
				descending = append(descending, field.Column)
			}
		}
		indexName := index.Name
		if indexName == "" {
			indexName = defaultIndexName(meta.Table, columns, index.Unique)
		}
		meta.Indexes = append(meta.Indexes, Index{
			Name:       indexName,
			Fields:     columns,
			Unique:     index.Unique,
			Condition:  index.Condition,
			Descending: descending,
		})
	}
	for _, field := range meta.Fields {
		if field.IndexDB {
			meta.Indexes = append(meta.Indexes, Index{
				Name:   defaultIndexName(meta.Table, []string{field.Column}, false),
				Fields: []string{field.Column},
			})
		}
	}
	for _, name := range options.NaturalKey {
		field := meta.FieldFor(name)
		if field == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Meta.NaturalKey", t.Name(), name)
		}
		if field.Relation != "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s field %q cannot be a relation in Meta.NaturalKey", t.Name(), name)
		}
		meta.NaturalKey = append(meta.NaturalKey, field.GoName)
	}
	for _, group := range meta.UniqueTogether {
		if len(group) == 0 {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has an empty Meta.UniqueTogether group", t.Name())
		}
		for _, name := range group {
			if meta.FieldFor(name) == nil {
				return nil, errs.ImproperlyConfigured(
					"foundry: %s has no field %q in Meta.UniqueTogether", t.Name(), name)
			}
		}
	}
	for _, constraint := range options.Constraints {
		if constraint.Name == "" {
			return nil, errs.ImproperlyConfigured("foundry: %s declares a constraint without a name", t.Name())
		}
		converted := Constraint{
			Name: constraint.Name, Check: constraint.Check, Condition: constraint.Condition,
			Expressions: append([]string(nil), constraint.Expressions...), To: constraint.To,
			Accessor: constraint.Accessor, ToFields: append([]string(nil), constraint.ToFields...), OnDelete: constraint.OnDelete,
		}
		if name := constraint.Accessor; name != "" {
			if constraint.To == "" || name == "pk" || strings.Contains(name, "__") || meta.FieldFor(name) != nil ||
				slices.ContainsFunc(meta.Constraints, func(other Constraint) bool { return other.Accessor == name }) {
				return nil, errs.ImproperlyConfigured(
					"foundry: constraint %s on %s has the invalid Accessor %q", constraint.Name, t.Name(), name)
			}
		}
		if len(constraint.Expressions) > 0 {
			if len(constraint.Fields) > 0 || constraint.Check != "" || constraint.To != "" || constraint.OnDelete != "" {
				return nil, errs.ImproperlyConfigured(
					"foundry: constraint %s on %s cannot combine Expressions with Fields, Check or To", constraint.Name, t.Name())
			}
			meta.Constraints = append(meta.Constraints, converted)
			continue
		}
		if constraint.To != "" {
			if constraint.Check != "" || constraint.Condition != "" || len(constraint.Fields) == 0 {
				return nil, errs.ImproperlyConfigured(
					"foundry: foreign key constraint %s on %s needs Fields and no Check or Condition", constraint.Name, t.Name())
			}
			if len(constraint.ToFields) > 0 && len(constraint.ToFields) != len(constraint.Fields) {
				return nil, errs.ImproperlyConfigured(
					"foundry: constraint %s on %s has %d Fields but %d ToFields",
					constraint.Name, t.Name(), len(constraint.Fields), len(constraint.ToFields))
			}
			switch query.NormalizeOnDelete(constraint.OnDelete) {
			case "", "CASCADE", "RESTRICT", "SET NULL", "NO ACTION":
			default:
				return nil, errs.ImproperlyConfigured(
					"foundry: constraint %s on %s has unsupported OnDelete %q", constraint.Name, t.Name(), constraint.OnDelete)
			}
		} else if len(constraint.ToFields) > 0 || constraint.OnDelete != "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: constraint %s on %s sets ToFields or OnDelete without To", constraint.Name, t.Name())
		}
		if constraint.Condition != "" && len(constraint.Fields) == 0 {
			return nil, errs.ImproperlyConfigured(
				"foundry: constraint %s on %s has a Condition without Fields", constraint.Name, t.Name())
		}
		if constraint.Check == "" {
			if len(constraint.Fields) == 0 {
				return nil, errs.ImproperlyConfigured(
					"foundry: constraint %s on %s needs Check or Fields", constraint.Name, t.Name())
			}
			for _, name := range constraint.Fields {
				field := meta.FieldFor(name)
				if field == nil {
					return nil, errs.ImproperlyConfigured(
						"foundry: constraint %s on %s references unknown field %q", constraint.Name, t.Name(), name)
				}
				converted.Fields = append(converted.Fields, field.Column)
			}
		} else if len(constraint.Fields) > 0 {
			return nil, errs.ImproperlyConfigured(
				"foundry: constraint %s on %s cannot be both check and unique", constraint.Name, t.Name())
		}
		meta.Constraints = append(meta.Constraints, converted)
	}
	if meta.GetLatestBy != "" && meta.FieldFor(meta.GetLatestBy) == nil {
		return nil, errs.ImproperlyConfigured(
			"foundry: %s has no field %q in Meta.GetLatestBy", t.Name(), meta.GetLatestBy)
	}
	for _, permission := range meta.Permissions {
		if permission.Codename == "" || permission.Name == "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s declares a permission without codename or name", t.Name())
		}
	}
	if options.Managed != nil {
		meta.Managed = *options.Managed
	}
	if meta.OrderWithRespectTo != "" {
		field := meta.FieldFor(meta.OrderWithRespectTo)
		if field == nil || (field.Type != ForeignKey && field.Type != OneToOne) {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s OrderWithRespectTo must name a relation field", t.Name())
		}
	}
	return meta, nil
}

func modelOptions(t reflect.Type) Meta {
	if provider, ok := reflect.New(t).Interface().(interface{ Meta() Meta }); ok {
		return provider.Meta()
	}
	if provider, ok := reflect.Zero(t).Interface().(interface{ Meta() Meta }); ok {
		return provider.Meta()
	}
	return Meta{}
}

// FieldFor finds a field by Go name or by column name.
func (m *ModelMeta) FieldFor(name string) *Field {
	if f, ok := m.byGoName[name]; ok {
		return f
	}
	return m.byColumn[name]
}

// Column returns the query column of a field.
func (m *ModelMeta) Column(name string) (query.Column, error) {
	f, err := m.localField(name)
	if err != nil {
		return query.Column{}, err
	}
	return query.Column{Name: f.Column}, nil
}

// localField resolves a name that must map to a column of this model. A path
// such as "Author__ID" is accepted because the foreign key column already holds
// that value; any other relation traversal is rejected instead of silently
// reading the key.
func (m *ModelMeta) localField(name string) (*Field, error) {
	head, rest, traversal := strings.Cut(name, "__")
	field := m.FieldFor(head)
	if field == nil {
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", m.GoType.Name(), name)
	}
	if !traversal {
		return field, nil
	}
	if field.Relation == ForeignKey || field.Relation == OneToOne {
		if target, err := metaForType(field.Target); err == nil && len(target.PK) == 1 {
			if rest == "pk" || target.FieldFor(rest) == target.PK[0] {
				return field, nil
			}
		}
	}
	return nil, errs.ImproperlyConfigured(
		"foundry: %s: %q traverses a relation, which is not supported here", m.GoType.Name(), name)
}

// OrderTerms resolves ordering names such as "-created" into IR terms.
func (m *ModelMeta) OrderTerms(names []string) ([]query.Order, error) {
	terms := make([]query.Order, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "?" {
			terms = append(terms, query.Order{Expr: query.Random{}})
			continue
		}
		desc, nullsFirst, nullsLast, fieldName := parseOrderTerm(name)
		name = fieldName
		field := m.FieldFor(name)
		if field == nil && name == "pk" && len(m.PK) == 1 {
			field = m.PK[0]
		}
		if field == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Ordering", m.GoType.Name(), name)
		}
		terms = append(terms, query.Order{
			Expr: query.Column{Name: field.Column}, Desc: desc,
			NullsFirst: nullsFirst, NullsLast: nullsLast,
		})
	}
	return terms, nil
}

func parseOrderTerm(name string) (desc, nullsFirst, nullsLast bool, field string) {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "-") {
		desc = true
		name = name[1:]
	}
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, "__nulls_first") {
		nullsFirst = true
		name = name[:len(name)-len("__nulls_first")]
	} else if strings.HasSuffix(lower, "__nulls_last") {
		nullsLast = true
		name = name[:len(name)-len("__nulls_last")]
	}
	return desc, nullsFirst, nullsLast, name
}

func foreignKeyTarget(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() != reflect.Struct {
		return nil, false
	}
	id, ok := t.FieldByName("ID")
	if !ok || id.Type.Kind() != reflect.Int64 {
		return nil, false
	}
	value, ok := t.FieldByName("Value")
	if !ok || value.Type.Kind() != reflect.Pointer {
		return nil, false
	}
	return value.Type.Elem(), true
}

func manyToManyTarget(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() != reflect.Struct || t.NumField() < 1 {
		return nil, false
	}
	first := t.Field(0)
	if first.Name != "_" {
		return nil, false
	}
	return first.Type, true
}

func validOnDelete(value string) bool {
	switch value {
	case "CASCADE", "PROTECT", "RESTRICT", "SET_NULL", "SET_DEFAULT", "DO_NOTHING", "NO ACTION":
		return true
	}
	return false
}

func defaultIndexName(table string, columns []string, unique bool) string {
	suffix := "_idx"
	if unique {
		suffix = "_uniq"
	}
	return table + "_" + strings.Join(columns, "_") + suffix
}

// fieldAt reads a (possibly inherited) field through an embedded parent model
// and returns an addressable, interfaceable value even when the embedded type
// itself is unexported (a common pattern in Go test and application packages).
func fieldAt(value reflect.Value, index []int) reflect.Value {
	target := value.FieldByIndex(index)
	if target.IsValid() && target.CanAddr() && !target.CanInterface() {
		return reflect.NewAt(target.Type(), unsafe.Pointer(target.UnsafeAddr())).Elem()
	}
	return target
}
