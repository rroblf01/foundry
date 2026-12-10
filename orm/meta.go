package orm

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/apps"
	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/internal/query"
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

	// AppLabel overrides the label derived from the package path.
	AppLabel string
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
}

// ModelMeta is the compiled description of a model struct.
type ModelMeta struct {
	GoType      reflect.Type
	Table       string
	AppLabel    string
	VerboseName string
	Fields      []*Field
	PK          *Field
	Ordering    []string

	modelIndex  []int
	modelOffset uintptr

	byGoName map[string]*Field
	byColumn map[string]*Field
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
	t := reflect.TypeOf((*T)(nil)).Elem()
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
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type == modelType {
			modelFieldIndex = i
			modelField = f
			break
		}
	}
	if modelFieldIndex < 0 {
		return nil, errs.ImproperlyConfigured(
			"foundry: model %s must embed foundry.Model", t)
	}

	options := modelOptions(t)
	meta := &ModelMeta{
		GoType:      t,
		VerboseName: options.VerboseName,
		Ordering:    options.Ordering,
		modelIndex:  append([]int(nil), modelField.Index...),
		modelOffset: modelField.Offset,
		byGoName:    make(map[string]*Field),
		byColumn:    make(map[string]*Field),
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

	pk := &Field{
		GoName:     "ID",
		Column:     "id",
		Type:       BigAutoField,
		SQLType:    "bigserial",
		Index:      append(append([]int(nil), modelField.Index...), idIndex),
		GoType:     reflect.TypeOf(int64(0)),
		PrimaryKey: true,
		Auto:       true,
	}
	meta.Fields = append(meta.Fields, pk)
	meta.PK = pk

	for i := 0; i < t.NumField(); i++ {
		if i == modelFieldIndex {
			continue
		}
		structField := t.Field(i)
		if structField.PkgPath != "" {
			continue // unexported
		}
		tag := structField.Tag.Get("foundry")
		if tag == "-" {
			continue
		}
		if tag == "" {
			return nil, errs.ImproperlyConfigured(
				"foundry: field %s.%s has no foundry tag (use `foundry:\"-\"` to ignore it)",
				t.Name(), structField.Name)
		}
		opts, err := parseTag(tag)
		if err != nil {
			return nil, fmt.Errorf("foundry: %s.%s: %w", t.Name(), structField.Name, err)
		}
		if opts.primaryKey {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s.%s declares a custom primary key, which is not supported yet; the embedded Model.ID is the primary key",
				t.Name(), structField.Name)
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
		field := &Field{
			GoName:     structField.Name,
			Column:     opts.column,
			Type:       opts.typ,
			SQLType:    sqlType,
			Index:      []int{i},
			GoType:     structField.Type,
			Null:       opts.null || structField.Type.Kind() == reflect.Pointer,
			Unique:     opts.unique,
			Blank:      opts.blank,
			HasDefault: opts.hasDefault,
			Default:    def,
			DefaultNow: opts.defaultNow,
			AutoNowAdd: opts.autoNowAdd,
			AutoNow:    opts.autoNow,
			MaxLength:  opts.maxLength,
			IndexDB:    opts.indexDB,
		}
		if field.Column == "" {
			field.Column = snakeCase(structField.Name)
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
	}
	meta.byGoName[pk.GoName] = pk
	meta.byColumn[pk.Column] = pk
	for _, name := range meta.Ordering {
		trimmed := strings.TrimPrefix(name, "-")
		if meta.FieldFor(trimmed) == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Meta.Ordering", t.Name(), trimmed)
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
	f := m.FieldFor(strings.SplitN(name, "__", 2)[0])
	if f == nil {
		return query.Column{}, errs.ImproperlyConfigured(
			"foundry: %s has no field %q", m.GoType.Name(), name)
	}
	return query.Column{Name: f.Column}, nil
}

// OrderTerms resolves ordering names such as "-created" into IR terms.
func (m *ModelMeta) OrderTerms(names []string) ([]query.Order, error) {
	terms := make([]query.Order, 0, len(names))
	for _, name := range names {
		desc := false
		if strings.HasPrefix(name, "-") {
			desc = true
			name = name[1:]
		}
		field := m.FieldFor(name)
		if field == nil {
			return nil, errs.ImproperlyConfigured(
				"foundry: %s has no field %q in Ordering", m.GoType.Name(), name)
		}
		terms = append(terms, query.Order{Expr: query.Column{Name: field.Column}, Desc: desc})
	}
	return terms, nil
}
