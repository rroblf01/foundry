// Package admin implements Foundry's automatic administration interface, the
// counterpart of django.contrib.admin.
package admin

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// Options configures how a model appears in the admin.
type Options struct {
	// VerboseName and VerboseNamePlural name the model in the admin. They
	// default to the model's Meta values, then to the type name (plus "s").
	VerboseName       string
	VerboseNamePlural string
	ListDisplay       []string
	// ListDisplayLinks names the changelist columns that link to the change
	// page. It defaults to the first ListDisplay column.
	ListDisplayLinks []string
	// EmptyValueDisplay replaces the default "-" for empty changelist values.
	EmptyValueDisplay string
	// SortableBy limits sortable changelist columns. Empty means every
	// ListDisplay column is sortable.
	SortableBy []string
	// DisplayOrderFields maps a ListDisplay column (usually one backed by
	// DisplayFuncs) to the model field used when that column is sorted.
	DisplayOrderFields map[string]string
	// DisplayLabels overrides changelist header labels by field name.
	DisplayLabels map[string]string
	// DisplayFuncs customises how a changelist cell is rendered. They receive
	// the raw column value.
	DisplayFuncs map[string]func(ctx context.Context, value any) string
	// ActionsOnTop and ActionsOnBottom control where the bulk-action controls
	// appear. With both false the controls stay at the bottom, preserving the
	// original layout.
	ActionsOnTop    bool
	ActionsOnBottom bool
	ListFilter      []string
	// CustomFilters adds named, typed changelist filters (date ranges,
	// arbitrary lookups, dynamic choices or TypedHooks.ApplyFilter handlers).
	CustomFilters []Filter
	// GetCustomFilters optionally returns custom filters per request. A nil
	// result falls back to CustomFilters.
	GetCustomFilters func(ctx context.Context) []Filter
	SearchFields     []string
	// SearchHelpText is shown under the changelist search box, typically to
	// say which fields are searched.
	SearchHelpText string
	// ShowFacets controls the object counts next to filter choices. The zero
	// value, FacetsAllow, offers a "Show counts" link.
	ShowFacets  ShowFacets
	Ordering    []string
	ListPerPage int
	// ListMaxShowAll is the largest result set that may be shown on one page
	// with ?all=1. Zero selects 200.
	ListMaxShowAll int
	// ShowFullResultCount controls whether the changelist runs an exact COUNT.
	// Nil keeps the default (true); false uses a probe query instead.
	ShowFullResultCount *bool
	Actions             []Action
	Inlines             []Inline
	// Fieldsets groups the change/add form. When non-empty it replaces the
	// default single block of form fields.
	Fieldsets []Fieldset
	// Fields selects and orders the form fields when Fieldsets is empty.
	Fields []string
	// Exclude removes fields from the form.
	Exclude []string
	// ReadOnlyFields lists fields shown as text instead of form inputs.
	ReadOnlyFields []string
	// SensitiveFields are masked in changelists, read-only values and history
	// messages/snapshots.
	SensitiveFields []string
	// ListEditable lists changelist columns edited in place. Every name must
	// also appear in ListDisplay and cannot be the first column.
	ListEditable []string
	// ListSelectRelated lists foreign keys to load with the changelist query.
	// Foreign key columns always display the related object's String(), loaded
	// in one query per relation, not per row.
	ListSelectRelated []string
	// DateHierarchy names a DateField/DateTimeField used for year/month/day
	// navigation in the changelist.
	DateHierarchy string
	// SplitDateTimeFields renders the named DateTimeFields as separate date
	// and time inputs on add/change forms.
	SplitDateTimeFields []string
	// RadioFields renders choice fields as radio buttons instead of a select.
	RadioFields []string
	// FilterHorizontal and FilterVertical render many-to-many fields as a
	// multi-select list instead of the compact default select.
	FilterHorizontal []string
	FilterVertical   []string
	// PrepopulatedFields fills a target field from source fields as the user
	// types. Keys and values are Go field names.
	PrepopulatedFields map[string][]string
	// SaveOnTop repeats the save/cancel buttons above the form fields.
	SaveOnTop bool
	// SaveAs adds a "Save as new" button to change forms.
	SaveAs bool
	// ShowSave, ShowSaveAndContinue, ShowSaveAndAddAnother, ShowDelete and
	// ShowClose control which form controls are rendered. Nil keeps the
	// default (true), preserving the standard admin buttons.
	ShowSave              *bool
	ShowSaveAndContinue   *bool
	ShowSaveAndAddAnother *bool
	ShowDelete            *bool
	ShowClose             *bool
	// RawIdFields lists foreign keys rendered as plain numeric inputs instead
	// of select boxes.
	RawIdFields []string
	// AutocompleteFields lists FK/M2M fields rendered with a searchable
	// autocomplete widget backed by the related admin's SearchFields.
	AutocompleteFields []string
	// Form optionally supplies a custom admin form. fields is nil for
	// add/change forms and contains ListEditable for changelist editing. When
	// nil the standard ModelForm built from the options above is used.
	Form func(fields []string) (Form, error)

	// FieldOverrides customises widgets/attributes by schema field type
	// ("TextField", "CharField", ...) or Go field name.
	FieldOverrides map[string]FieldOverride

	// ViewOnSite returns a public URL for a saved object. When nil no link is
	// rendered.
	ViewOnSite func(object any) string
	// Response hooks can override the redirect after a successful add,
	// change or delete. The bool reports whether the hook handled the
	// response.
	ResponseAdd    func(ctx context.Context, object any) (string, bool, error)
	ResponseChange func(ctx context.Context, object any) (string, bool, error)
	ResponseDelete func(ctx context.Context, object any) (string, bool, error)
	// ChangeMessage builds the history message for a change. When nil the
	// default field diff is used.
	ChangeMessage func(before, after map[string]any) string
	// MessageUser overrides how success notifications are delivered. When nil
	// they go through the messages middleware.
	MessageUser func(r *web.Request, user *auth.User, level, text string)

	// Log hooks override history recording.
	LogAddition func(ctx context.Context, user *auth.User, objectID int64, objectRepr string) error
	LogChange   func(ctx context.Context, user *auth.User, objectID int64, objectRepr, message string) error
	LogDeletion func(ctx context.Context, user *auth.User, objectID int64, objectRepr string) error

	// Dynamic changelist/form hooks. They run for every request; nil falls
	// back to the static options above.
	GetListDisplay    func(ctx context.Context) []string
	GetListFilter     func(ctx context.Context) []string
	GetSearchFields   func(ctx context.Context) []string
	GetOrdering       func(ctx context.Context) []string
	GetReadonlyFields func(ctx context.Context) []string

	// Dynamic action hooks. They run per request and receive the changelist
	// context. GetActions returns nil to fall back to Actions; a non-nil empty
	// slice hides all actions. GetAction overrides or adds individual actions.
	GetActions func(ctx context.Context) []Action
	GetAction  func(ctx context.Context, name string) (Action, bool)

	// GetInitial returns initial values for add forms, keyed by Go field name.
	// Values in the query string ("?Name=x") override them.
	GetInitial func(ctx context.Context) map[string]any

	// Dynamic hooks. They receive the current object (nil on add pages).
	GetFields          func(ctx context.Context, object any) []string
	GetFieldsets       func(ctx context.Context, object any) []Fieldset
	GetForm            func(ctx context.Context, object any) (Form, error)
	GetInlineInstances func(ctx context.Context, object any) []Inline
	// GetFormsets is an alias for GetInlineInstances, named after Django's
	// hook for familiarity.
	GetFormsets func(ctx context.Context, object any) []Inline

	// Formfield hooks customise a model field before rendering. They receive
	// the schema field and the forms field, which can be mutated in place.
	FormfieldForDbField     func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForForeignKey  func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForManyToMany  func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForChoiceField func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)

	// Permission hooks override the default codename checks. A nil hook falls
	// back to the auth permission system. Superusers bypass hooks.
	HasViewPermission   func(ctx context.Context, user *auth.User, object any) bool
	HasAddPermission    func(ctx context.Context, user *auth.User, object any) bool
	HasChangePermission func(ctx context.Context, user *auth.User, object any) bool
	HasDeletePermission func(ctx context.Context, user *auth.User, object any) bool
	// HasModulePermission returning false hides the model from the dashboard
	// and sidebar. It does not restrict the pages themselves.
	HasModulePermission func(ctx context.Context, user *auth.User) bool
}

// FieldOverride customises one admin form field.
type FieldOverride struct {
	Attrs  map[string]string
	Widget func(ctx context.Context, values []string, name, id string) string
}

// Fieldset is a named group of fields on the admin add/change form.
type Fieldset struct {
	Name        string
	Classes     string
	Description string
	Fields      []Field
}

// Field is one entry inside a Fieldset. Fields that are not part of the
// model form are shown read-only.
type Field struct {
	Name        string
	Classes     string
	Description string
}

// Action is a bulk operation available in the changelist.
type Action struct {
	Name  string
	Label string

	// LogAction is the LogEntry action ("change" or "delete"). It defaults to
	// "change" for custom actions.
	LogAction string

	// LogMessage overrides the history message. It defaults to Label.
	LogMessage string

	// RequiresConfirmation shows an intermediate confirmation page.
	RequiresConfirmation bool

	// Permission is an optional codename required to run the action.
	Permission string

	// BatchSize splits large selections into chunks. Zero runs one call.
	BatchSize int

	// Preview, when set, returns a human-readable dry-run summary. It must not
	// modify data.
	Preview func(ctx context.Context, ids []int64) (string, error)

	Run func(ctx context.Context, ids []int64) error
}

// Inline shows related objects on a change page. Inlines built with
// EditableInlineFor also accept new rows and edits.
type Inline struct {
	Label string

	// Permission is an optional codename required to render and save the
	// inline. Superusers bypass it.
	Permission string

	fields []string
	schema orm.SchemaModel
	list   func(ctx context.Context, parentID int64) ([]map[string]any, error)

	editable bool
	prefix   string
	// Extra is the number of blank rows rendered for a new inline. Zero
	// selects one.
	Extra int
	// MinNum and MaxNum bound the number of inline forms.
	MinNum int
	MaxNum int
	// CanDelete enables the per-row delete checkbox.
	CanDelete bool
	// CanDeleteExtra also renders the delete checkbox on new (extra) rows.
	// EditableInlineFor defaults it to true.
	CanDeleteExtra bool
	// Dynamic inline hooks. Nil falls back to the static fields above.
	GetExtra  func(ctx context.Context) int
	GetMinNum func(ctx context.Context) int
	GetMaxNum func(ctx context.Context) int
	Queryset  func(ctx context.Context, parentID int64) ([]map[string]any, error)
	// Per-inline formfield hooks mirror the admin-wide hooks.
	FormfieldForDbField     func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForForeignKey  func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForManyToMany  func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	FormfieldForChoiceField func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field)
	// Style is "tabular" or "stacked"; it only affects CSS classes.
	Style string
	// ShowChangeLink links each saved row to its own admin change page.
	ShowChangeLink bool
	// Nested lists child inline forms rendered inside every editable row of
	// this inline. Children must be editable inlines built with
	// EditableInlineFor/TabularInlineFor/StackedInlineFor.
	Nested []Inline
	// BasePath is the admin mount prefix used by change links. It is filled
	// automatically when the inline is registered.
	BasePath         string
	bind             func(*Inline)
	enctype          string
	parentField      string
	generic          bool
	contentTypeField string
	objectIDField    string
	parentApp        string
	parentModel      string
	render           func(r *web.Request, parentID int64) (string, error)
	save             func(ctx context.Context, r *web.Request, parentID int64) error
	renderWithPrefix func(r *web.Request, parentID int64, prefix string) (string, error)
	saveWithPrefix   func(ctx context.Context, r *web.Request, parentID int64, prefix string) error
}

// CustomInlineOptions describes an application-defined inline.
type CustomInlineOptions struct {
	Label      string
	Permission string
	Editable   bool
	Render     func(r *web.Request, parentID int64) (string, error)
	Save       func(ctx context.Context, r *web.Request, parentID int64) error
}

// CustomInline builds an inline whose rendering and saving are supplied by the
// application.
func CustomInline(options CustomInlineOptions) Inline {
	inline := Inline{
		Label: options.Label, Permission: options.Permission,
		editable: options.Editable, render: options.Render, save: options.Save,
	}
	if inline.Label == "" {
		inline.Label = "Inline"
	}
	return inline
}

// InlineFor builds a read-only inline for a related model.
func InlineFor[T any](parentField string, fields ...string) Inline {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		panic(err)
	}
	names := fields
	if len(names) == 0 {
		for _, field := range schema.Fields {
			if !field.PrimaryKey {
				names = append(names, field.Name)
			}
		}
	}
	return Inline{
		Label:  schema.Name,
		fields: names,
		schema: schema,
		list: func(ctx context.Context, parentID int64) ([]map[string]any, error) {
			records, err := orm.Objects[T]().Filter(parentField, parentID).Values(ctx, names...)
			if err != nil {
				return nil, err
			}
			byName := make(map[string]orm.SchemaField, len(schema.Fields))
			for _, field := range schema.Fields {
				byName[field.Name] = field
			}
			rows := make([]map[string]any, 0, len(records))
			for _, record := range records {
				row := make(map[string]any, len(names))
				for _, name := range names {
					row[name] = record[byName[name].Column]
				}
				rows = append(rows, row)
			}
			return rows, nil
		},
	}
}

// Form is the interface used by admin add/change views. Custom forms can wrap
// a form returned by NewForm and override rendering or validation.
type Form interface {
	Bind(values url.Values)
	BindRequest(request *http.Request) error
	Enctype() string
	IsValid() bool
	Errors() map[string][]string
	Fields() []*forms.Field
	AsDiv() string
	FieldDiv(name string) (string, bool)
	FieldDivWith(name, classes string) (string, bool)
	SetFieldWidget(name string, widget func(ctx context.Context, values []string, name, id string) string) bool
	SetInitial(map[string]any)
	SetInitialModel(ctx context.Context, model any) error
	SaveNew(ctx context.Context) (any, error)
	SaveExisting(ctx context.Context, model any) error
}

type modelForm[T any] struct {
	inner      *forms.ModelForm[T]
	beforeSave func(ctx context.Context, object *T, change bool) error
	afterSave  func(ctx context.Context, object *T, change bool) error
}

// save stores model through the form, running the admin save hooks.
func (m *modelForm[T]) save(ctx context.Context, model *T, change bool) error {
	previous := m.inner.BeforeSave
	if m.beforeSave != nil {
		m.inner.BeforeSave = func(ctx context.Context, object *T) error {
			return m.beforeSave(ctx, object, change)
		}
		defer func() { m.inner.BeforeSave = previous }()
	}
	if err := m.inner.Save(ctx, model); err != nil {
		return err
	}
	if m.afterSave != nil {
		return m.afterSave(ctx, model, change)
	}
	return nil
}

func (m *modelForm[T]) Bind(values url.Values) { m.inner.Bind(values) }
func (m *modelForm[T]) BindRequest(request *http.Request) error {
	return m.inner.BindRequest(request)
}

func (m *modelForm[T]) BindStreamingRequest(request *http.Request) error {
	return m.inner.BindStreamingRequest(request)
}

func (m *modelForm[T]) Close() error    { return m.inner.Close() }
func (m *modelForm[T]) Enctype() string { return m.inner.Enctype() }
func (m *modelForm[T]) IsValid() bool   { return m.inner.IsValid() }
func (m *modelForm[T]) Errors() map[string][]string {
	return m.inner.Errors()
}
func (m *modelForm[T]) Fields() []*forms.Field { return m.inner.Fields() }
func (m *modelForm[T]) AsDiv() string          { return m.inner.AsDiv() }
func (m *modelForm[T]) FieldDiv(name string) (string, bool) {
	return m.inner.FieldDiv(name)
}
func (m *modelForm[T]) FieldDivWith(name, classes string) (string, bool) {
	return m.inner.FieldDivWith(name, classes)
}
func (m *modelForm[T]) SetFieldWidget(name string, widget func(ctx context.Context, values []string, name, id string) string) bool {
	return m.inner.SetFieldWidget(name, widget)
}
func (m *modelForm[T]) SetInitial(values map[string]any) {
	m.inner.SetInitial(values)
}
func (m *modelForm[T]) SetInitialModel(ctx context.Context, model any) error {
	return m.inner.SetInitialModel(ctx, model)
}
func (m *modelForm[T]) SaveNew(ctx context.Context) (any, error) {
	model := new(T)
	if err := m.save(ctx, model, false); err != nil {
		return nil, err
	}
	return model, nil
}
func (m *modelForm[T]) SaveExisting(ctx context.Context, model any) error {
	typed, ok := model.(*T)
	if !ok {
		return errs.ImproperlyConfigured("admin: unexpected model type %T", model)
	}
	return m.save(ctx, typed, true)
}

// NewForm returns the standard model-backed admin form for T. Custom forms can
// wrap it to add rendering or validation.
func NewForm[T any](include ...string) (Form, error) {
	inner, err := forms.NewModelForm[T](include...)
	if err != nil {
		return nil, err
	}
	return &modelForm[T]{inner: inner}, nil
}

type listResult struct {
	Total   int64
	More    bool
	Counted bool
}

type listQuery struct {
	Search     string
	Filters    map[string]string
	Order      string
	Offset     int
	Limit      int
	Columns    []string
	DateField  string
	FilterDefs map[string]Filter
	Year       int
	Month      int
	Day        int
}

// ModelAdmin is one registered model.
type ModelAdmin struct {
	// Site is the admin site that owns this registration.
	Site        *AdminSite
	AppLabel    string
	Name        string
	Key         string
	VerboseName string
	// VerboseNamePlural names the model in lists and navigation.
	VerboseNamePlural string
	Schema            orm.SchemaModel
	Options           Options

	fieldOrder []string
	exclude    map[string]bool
	// computed names the TypedHooks.Columns.
	computed map[string]bool

	countRows      func(ctx context.Context, query listQuery) (int64, error)
	listRows       func(ctx context.Context, query listQuery) ([]map[string]any, int64, error)
	listRowsResult func(ctx context.Context, query listQuery) ([]map[string]any, listResult, error)
	get            func(ctx context.Context, id int64) (any, error)
	rowValues      func(ctx context.Context, id int64) (map[string]any, error)
	newModel       func() any
	newForm        func() (Form, error)
	newFormFor     func(ctx context.Context, object any) (Form, error)
	newListForm    func() (Form, error)
	dateHierarchy  func(ctx context.Context, query listQuery) (*DateHierarchy, error)
	distinctValues func(ctx context.Context, fieldName string) ([]any, error)
	canApplyFilter bool
	deleteIDs      func(ctx context.Context, ids []int64) error
	restoreValues  func(ctx context.Context, id int64, values map[string]any) error
}

// Register adds a model to the default admin site. Options names refer to Go
// field names.
func Register[T any](options Options) error {
	return RegisterOn[T](DefaultSite, options)
}

// TypedHooks customises the queryset used by a registered model. They are
// generic so applications keep full type safety.
type TypedHooks[T any] struct {
	// GetQueryset runs before search, filters and ordering.
	GetQueryset func(ctx context.Context, qs *orm.QuerySet[T]) *orm.QuerySet[T]
	// GetSearchResults replaces the default SearchFields handling when non-nil.
	GetSearchResults func(ctx context.Context, qs *orm.QuerySet[T], term string) *orm.QuerySet[T]
	// ApplyFilter handles an active custom filter. Returning a nil queryset
	// falls back to the Filter's Field/Lookup configuration.
	ApplyFilter func(ctx context.Context, qs *orm.QuerySet[T], name, value string) (*orm.QuerySet[T], error)

	// Columns are computed changelist columns that receive the whole object,
	// like a ModelAdmin method listed in list_display. Name them in
	// ListDisplay; map one to a field in DisplayOrderFields to make it
	// sortable.
	Columns map[string]func(ctx context.Context, object *T) string
	// BeforeSave is the counterpart of save_model: it can complete or veto
	// (with an *errs.ValidationError) the object before it is validated and
	// stored. change is false on add. admin.RequestUser(ctx) is the editor.
	BeforeSave func(ctx context.Context, object *T, change bool) error
	// AfterSave runs in the same transaction once the object is stored.
	AfterSave func(ctx context.Context, object *T, change bool) error
	// BeforeDelete runs in the deleting transaction, both for the delete page
	// and for "Delete selected" (delete_model and delete_queryset).
	BeforeDelete func(ctx context.Context, ids []int64) error
}

// RegisterOn adds a model to a specific admin site.
func RegisterOn[T any](site *AdminSite, options Options) error {
	return RegisterWith[T](site, options, TypedHooks[T]{})
}

// RegisterWith adds a model with typed queryset hooks.
func RegisterWith[T any](site *AdminSite, options Options, hooks TypedHooks[T]) error {
	if site == nil {
		site = DefaultSite
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return err
	}
	label := strings.ToLower(schema.Name)
	key := schema.AppLabel + "/" + label
	if _, exists := site.lookupKey(key); exists {
		return fmt.Errorf("admin: model %s is already registered", key)
	}
	fields := make(map[string]orm.SchemaField, len(schema.Fields))
	for _, field := range schema.Fields {
		fields[field.Name] = field
	}
	validate := func(names []string, option string) error {
		for _, name := range names {
			if _, ok := fields[name]; !ok {
				return fmt.Errorf("admin: %s references unknown field %q on %s", option, name, schema.Name)
			}
		}
		return nil
	}
	for _, name := range options.ListDisplay {
		if _, ok := fields[name]; ok {
			continue
		}
		if _, ok := options.DisplayFuncs[name]; ok {
			continue
		}
		if hooks.Columns[name] != nil {
			continue
		}
		return fmt.Errorf("admin: ListDisplay references unknown field %q on %s", name, schema.Name)
	}
	for _, name := range options.SortableBy {
		if _, ok := fields[name]; ok {
			continue
		}
		if target, mapped := options.DisplayOrderFields[name]; mapped {
			if _, ok := fields[target]; !ok {
				return fmt.Errorf("admin: DisplayOrderFields column %q orders by unknown field %q on %s", name, target, schema.Name)
			}
			continue
		}
		return fmt.Errorf("admin: SortableBy references unknown field %q on %s", name, schema.Name)
	}
	if err := validate(options.ListFilter, "ListFilter"); err != nil {
		return err
	}
	customFilterNames := make(map[string]bool, len(options.CustomFilters))
	for _, filter := range options.CustomFilters {
		if err := validateCustomFilter(filter, fields, hooks.ApplyFilter != nil); err != nil {
			return fmt.Errorf("%w on %s", err, schema.Name)
		}
		if customFilterNames[filter.Name] {
			return fmt.Errorf("admin: CustomFilters repeats %q on %s", filter.Name, schema.Name)
		}
		for _, name := range options.ListFilter {
			if name == filter.Name {
				return fmt.Errorf("admin: filter %q is in both ListFilter and CustomFilters on %s", filter.Name, schema.Name)
			}
		}
		customFilterNames[filter.Name] = true
	}
	searchNames := make([]string, len(options.SearchFields))
	for i, token := range options.SearchFields {
		searchNames[i] = searchFieldName(token)
	}
	var directSearch []string
	for _, name := range searchNames {
		if !strings.Contains(name, "__") {
			directSearch = append(directSearch, name)
			continue
		}
		// A path through relations, such as "Author__Name".
		models := make(map[string]orm.SchemaModel)
		for _, model := range orm.Schema() {
			models[model.Table] = model
		}
		if !searchPathExists(models, schema, name) {
			return fmt.Errorf("admin: SearchFields references unknown path %q on %s", name, schema.Name)
		}
	}
	if err := validate(directSearch, "SearchFields"); err != nil {
		return err
	}
	if err := validate(options.Fields, "Fields"); err != nil {
		return err
	}
	if err := validate(options.Exclude, "Exclude"); err != nil {
		return err
	}
	if err := validate(options.ReadOnlyFields, "ReadOnlyFields"); err != nil {
		return err
	}
	for _, name := range options.SensitiveFields {
		if _, ok := fields[name]; ok {
			continue
		}
		found := false
		for _, relation := range schema.ManyToMany {
			if relation.Name == name {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("admin: SensitiveFields references unknown field %q on %s", name, schema.Name)
		}
	}
	if err := validate(options.ListEditable, "ListEditable"); err != nil {
		return err
	}
	if err := validate(options.ListSelectRelated, "ListSelectRelated"); err != nil {
		return err
	}
	for _, name := range options.RawIdFields {
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("admin: RawIdFields references unknown field %q on %s", name, schema.Name)
		}
		if field.TargetTable == "" {
			return fmt.Errorf("admin: RawIdFields field %q on %s is not a relation", name, schema.Name)
		}
	}
	relationTargets := make(map[string]string, len(schema.Fields)+len(schema.ManyToMany))
	for _, field := range schema.Fields {
		if field.TargetTable != "" {
			relationTargets[field.Name] = field.TargetTable
		}
	}
	for _, relation := range schema.ManyToMany {
		relationTargets[relation.Name] = relation.TargetTable
	}
	for _, name := range options.AutocompleteFields {
		if _, ok := relationTargets[name]; !ok {
			if _, exists := fields[name]; exists {
				return fmt.Errorf("admin: AutocompleteFields field %q on %s is not a relation", name, schema.Name)
			}
			return fmt.Errorf("admin: AutocompleteFields references unknown field %q on %s", name, schema.Name)
		}
	}
	for _, name := range options.RawIdFields {
		for _, autocomplete := range options.AutocompleteFields {
			if name == autocomplete {
				return fmt.Errorf("admin: field %q on %s cannot be in both RawIdFields and AutocompleteFields", name, schema.Name)
			}
		}
	}
	if options.DateHierarchy != "" {
		field, ok := fields[options.DateHierarchy]
		if !ok {
			return fmt.Errorf("admin: DateHierarchy references unknown field %q on %s", options.DateHierarchy, schema.Name)
		}
		if field.Type != "DateField" && field.Type != "DateTimeField" {
			return fmt.Errorf("admin: DateHierarchy field %q on %s is not a date", options.DateHierarchy, schema.Name)
		}
	}
	for _, name := range options.SplitDateTimeFields {
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("admin: SplitDateTimeFields references unknown field %q on %s", name, schema.Name)
		}
		if field.Type != "DateTimeField" {
			return fmt.Errorf("admin: SplitDateTimeFields field %q on %s is not a DateTimeField", name, schema.Name)
		}
	}
	for _, name := range options.RadioFields {
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("admin: RadioFields references unknown field %q on %s", name, schema.Name)
		}
		if len(field.Choices) == 0 {
			return fmt.Errorf("admin: RadioFields field %q on %s has no choices", name, schema.Name)
		}
	}
	for target, sources := range options.PrepopulatedFields {
		if _, ok := fields[target]; !ok {
			return fmt.Errorf("admin: PrepopulatedFields references unknown target %q on %s", target, schema.Name)
		}
		for _, source := range sources {
			if _, ok := fields[source]; !ok {
				return fmt.Errorf("admin: PrepopulatedFields source %q on %s does not exist", source, schema.Name)
			}
		}
	}
	for _, name := range options.ListSelectRelated {
		field := fields[name]
		if field.TargetTable == "" {
			return fmt.Errorf("admin: ListSelectRelated field %q on %s is not a relation", name, schema.Name)
		}
		if strings.Contains(name, "__") {
			return fmt.Errorf("admin: ListSelectRelated does not support nested lookup %q on %s", name, schema.Name)
		}
	}
	if len(options.Fieldsets) > 0 && len(options.Fields) > 0 {
		return fmt.Errorf("admin: Fields and Fieldsets cannot both be specified on %s", schema.Name)
	}
	if len(options.Fields) > 0 && len(options.Exclude) > 0 {
		return fmt.Errorf("admin: Fields and Exclude cannot both be specified on %s", schema.Name)
	}
	for _, fieldset := range options.Fieldsets {
		for _, field := range fieldset.Fields {
			if _, ok := fields[field.Name]; !ok {
				return fmt.Errorf("admin: Fieldsets references unknown field %q on %s", field.Name, schema.Name)
			}
		}
	}
	excluded := make(map[string]bool, len(options.Exclude))
	for _, name := range options.Exclude {
		excluded[name] = true
	}
	readonly := make(map[string]bool, len(options.ReadOnlyFields))
	for _, name := range options.ReadOnlyFields {
		readonly[name] = true
	}
	var fieldOrder []string
	switch {
	case len(options.Fieldsets) > 0:
		for _, fieldset := range options.Fieldsets {
			for _, field := range fieldset.Fields {
				if excluded[field.Name] {
					continue
				}
				fieldOrder = append(fieldOrder, field.Name)
			}
		}
	case len(options.Fields) > 0:
		for _, name := range options.Fields {
			if excluded[name] {
				continue
			}
			fieldOrder = append(fieldOrder, name)
		}
	default:
		for _, field := range schema.Fields {
			if excluded[field.Name] {
				continue
			}
			fieldOrder = append(fieldOrder, field.Name)
		}
		for _, relation := range schema.ManyToMany {
			if excluded[relation.Name] {
				continue
			}
			fieldOrder = append(fieldOrder, relation.Name)
		}
	}
	var formFields []string
	for _, name := range fieldOrder {
		if !readonly[name] {
			formFields = append(formFields, name)
		}
	}
	restricted := len(options.Fieldsets) > 0 || len(options.Fields) > 0 ||
		len(options.Exclude) > 0 || len(options.ReadOnlyFields) > 0
	if restricted && len(formFields) == 0 {
		formFields = []string{"__foundry_no_fields__"}
	}
	if len(options.ListDisplay) == 0 {
		for _, field := range schema.Fields {
			if field.PrimaryKey {
				continue
			}
			if field.Type == "TextField" {
				continue
			}
			options.ListDisplay = append(options.ListDisplay, field.Name)
			if len(options.ListDisplay) == 6 {
				break
			}
		}
	}
	displaySet := make(map[string]bool, len(options.ListDisplay))
	for _, name := range options.ListDisplay {
		displaySet[name] = true
	}
	for _, name := range options.ListDisplayLinks {
		if !displaySet[name] {
			return fmt.Errorf("admin: ListDisplayLinks field %q on %s must also be in ListDisplay", name, schema.Name)
		}
	}
	for _, name := range options.SortableBy {
		if !displaySet[name] {
			return fmt.Errorf("admin: SortableBy field %q on %s must also be in ListDisplay", name, schema.Name)
		}
	}
	for column, target := range options.DisplayOrderFields {
		if !displaySet[column] {
			return fmt.Errorf("admin: DisplayOrderFields column %q on %s must also be in ListDisplay", column, schema.Name)
		}
		if _, ok := fields[target]; !ok {
			return fmt.Errorf("admin: DisplayOrderFields column %q orders by unknown field %q on %s", column, target, schema.Name)
		}
	}
	multipleRelations := make(map[string]bool, len(schema.ManyToMany))
	for _, relation := range schema.ManyToMany {
		multipleRelations[relation.Name] = true
	}
	for _, group := range [][]string{options.FilterHorizontal, options.FilterVertical} {
		for _, name := range group {
			if !multipleRelations[name] {
				return fmt.Errorf("admin: filter widget field %q on %s is not a many-to-many relation", name, schema.Name)
			}
		}
	}
	for name := range options.DisplayLabels {
		if !displaySet[name] {
			return fmt.Errorf("admin: DisplayLabels field %q on %s must also be in ListDisplay", name, schema.Name)
		}
	}
	for name := range options.DisplayFuncs {
		if !displaySet[name] {
			return fmt.Errorf("admin: DisplayFuncs field %q on %s must also be in ListDisplay", name, schema.Name)
		}
	}
	if len(options.ListDisplayLinks) == 0 && len(options.ListDisplay) > 0 {
		options.ListDisplayLinks = []string{options.ListDisplay[0]}
	}
	if options.EmptyValueDisplay == "" {
		options.EmptyValueDisplay = "-"
	}
	for _, name := range options.ListEditable {
		field, ok := fields[name]
		if !ok {
			return fmt.Errorf("admin: ListEditable references unknown field %q on %s", name, schema.Name)
		}
		if field.PrimaryKey || field.Auto || field.AutoNow || field.AutoNowAdd {
			return fmt.Errorf("admin: ListEditable field %q on %s is not editable", name, schema.Name)
		}
		if field.Type == "ForeignKey" || field.Type == "OneToOne" {
			return fmt.Errorf("admin: ListEditable field %q on %s is a relation", name, schema.Name)
		}
		foundInDisplay := false
		for index, display := range options.ListDisplay {
			if display != name {
				continue
			}
			foundInDisplay = true
			if index == 0 {
				return fmt.Errorf("admin: ListEditable field %q on %s cannot be the first ListDisplay column", name, schema.Name)
			}
		}
		if !foundInDisplay {
			return fmt.Errorf("admin: ListEditable field %q on %s must also be in ListDisplay", name, schema.Name)
		}
	}
	if options.ListPerPage <= 0 {
		options.ListPerPage = 50
	}
	if options.ListMaxShowAll <= 0 {
		options.ListMaxShowAll = 200
	}
	options.VerboseName, options.VerboseNamePlural = verboseNames(schema, options.VerboseName, options.VerboseNamePlural)

	admin := &ModelAdmin{
		Site:              site,
		AppLabel:          schema.AppLabel,
		Name:              schema.Name,
		Key:               key,
		VerboseName:       options.VerboseName,
		VerboseNamePlural: options.VerboseNamePlural,
		Schema:            schema,
		Options:           options,
		fieldOrder:        fieldOrder,
		exclude:           excluded,
		canApplyFilter:    hooks.ApplyFilter != nil,
	}
	admin.newModel = func() any { return new(T) }
	if len(hooks.Columns) > 0 {
		admin.computed = make(map[string]bool, len(hooks.Columns))
		for name := range hooks.Columns {
			admin.computed[name] = true
		}
	}
	rawIDs := append([]string(nil), options.RawIdFields...)
	autocomplete := append([]string(nil), options.AutocompleteFields...)
	multiple := make(map[string]bool, len(schema.ManyToMany))
	for _, relation := range schema.ManyToMany {
		multiple[relation.Name] = true
	}
	buildForm := func(ctx context.Context, includeFields []string, object any) (Form, error) {
		if len(includeFields) > 0 {
			includeFields = filterFieldNames(includeFields, admin.ReadonlyFieldsFor(ctx))
			if len(includeFields) == 0 {
				includeFields = []string{"__foundry_no_fields__"}
			}
		}
		inner, err := forms.NewModelForm[T](includeFields...)
		if err != nil {
			return nil, err
		}
		relations := make(map[string]bool, len(schema.ManyToMany))
		for _, relation := range schema.ManyToMany {
			relations[relation.Name] = true
		}
		for _, formField := range inner.Fields() {
			schemaField, ok := fieldByName(schema, formField.Name)
			if ok && containsString(options.SplitDateTimeFields, formField.Name) {
				formField.SplitDateTime = true
			}
			if !ok {
				if relations[formField.Name] && options.FormfieldForManyToMany != nil {
					options.FormfieldForManyToMany(ctx, object, orm.SchemaField{Name: formField.Name}, formField)
				}
				continue
			}
			if options.FormfieldForDbField != nil {
				options.FormfieldForDbField(ctx, object, schemaField, formField)
			}
			if schemaField.Type == "ForeignKey" || schemaField.Type == "OneToOne" {
				if options.FormfieldForForeignKey != nil {
					options.FormfieldForForeignKey(ctx, object, schemaField, formField)
				}
			}
			if len(schemaField.Choices) > 0 && options.FormfieldForChoiceField != nil {
				options.FormfieldForChoiceField(ctx, object, schemaField, formField)
			}
			override, ok := options.FieldOverrides[schemaField.Type]
			if !ok {
				override, ok = options.FieldOverrides[formField.Name]
			}
			if !ok {
				continue
			}
			if formField.Attrs == nil {
				formField.Attrs = make(map[string]string)
			}
			for key, value := range override.Attrs {
				formField.Attrs[key] = value
			}
			if override.Widget != nil {
				formField.Widget = override.Widget
			}
		}
		for _, name := range rawIDs {
			inner.SetFieldWidget(name, rawIDWidget)
		}
		for _, name := range autocomplete {
			fieldName := name
			isMultiple := multiple[name]
			inner.SetFieldWidget(name, func(ctx context.Context, values []string, htmlName, id string) string {
				return admin.autocompleteWidget(ctx, fieldName, isMultiple, values, htmlName, id)
			})
		}
		for _, name := range options.RadioFields {
			schemaField := fields[name]
			inner.SetFieldWidget(name, func(_ context.Context, values []string, htmlName, id string) string {
				return radioWidget(schemaField, values, htmlName, id)
			})
		}
		for _, group := range []struct {
			names    []string
			vertical bool
		}{
			{options.FilterHorizontal, false},
			{options.FilterVertical, true},
		} {
			for _, name := range group.names {
				formField := findFormField(inner, name)
				if formField == nil {
					continue
				}
				vertical := group.vertical
				inner.SetFieldWidget(name, func(ctx context.Context, values []string, htmlName, id string) string {
					return filterSelectWidget(formField.ModelOptions(ctx), values, htmlName, id, vertical)
				})
			}
		}
		return &modelForm[T]{inner: inner, beforeSave: hooks.BeforeSave, afterSave: hooks.AfterSave}, nil
	}
	defaultForm := func() (Form, error) { return buildForm(context.Background(), formFields, nil) }
	if options.Form != nil {
		custom := options.Form
		admin.newForm = func() (Form, error) { return custom(nil) }
		admin.newFormFor = func(ctx context.Context, object any) (Form, error) {
			if options.GetForm != nil {
				return options.GetForm(ctx, object)
			}
			return custom(nil)
		}
		admin.newListForm = func() (Form, error) {
			return custom(append([]string(nil), options.ListEditable...))
		}
	} else {
		admin.newForm = defaultForm
		admin.newFormFor = func(ctx context.Context, object any) (Form, error) {
			if options.GetForm != nil {
				return options.GetForm(ctx, object)
			}
			fields := formFields
			if options.GetFields != nil {
				fields = options.GetFields(ctx, object)
				if len(fields) == 0 {
					fields = []string{"__foundry_no_fields__"}
				}
			}
			return buildForm(ctx, fields, object)
		}
		admin.newListForm = func() (Form, error) {
			inner, err := forms.NewModelForm[T](options.ListEditable...)
			if err != nil {
				return nil, err
			}
			return &modelForm[T]{inner: inner, beforeSave: hooks.BeforeSave, afterSave: hooks.AfterSave}, nil
		}
	}
	pkName := primaryKeyName(schema)
	admin.get = func(ctx context.Context, id int64) (any, error) {
		return orm.Objects[T]().Get(ctx, pkName, id)
	}
	admin.deleteIDs = func(ctx context.Context, ids []int64) error {
		if hooks.BeforeDelete != nil {
			if err := hooks.BeforeDelete(ctx, ids); err != nil {
				return err
			}
		}
		_, err := orm.Objects[T]().Filter(pkName+"__in", ids).Delete(ctx)
		return err
	}
	admin.restoreValues = func(ctx context.Context, id int64, values map[string]any) error {
		connection, err := orm.Connection(context.Background(), "")
		if err != nil {
			return err
		}
		exists, err := orm.Objects[T]().Filter(pkName, id).Exists(ctx)
		if err != nil {
			return err
		}
		dialect := connection.Dialect()
		quote := dialect.QuoteIdent
		var columns []string
		var args []any
		for _, field := range schema.Fields {
			if exists && field.PrimaryKey {
				continue
			}
			value, ok := values[field.Name]
			if !ok {
				continue
			}
			columns = append(columns, quote(field.Column))
			args = append(args, value)
		}
		if len(columns) == 0 {
			return nil
		}
		pkColumn := schema.Fields[0].Column
		for _, field := range schema.Fields {
			if field.Name == pkName {
				pkColumn = field.Column
				break
			}
		}
		var builder strings.Builder
		if exists {
			builder.WriteString("UPDATE ")
			builder.WriteString(quote(schema.Table))
			builder.WriteString(" SET ")
			for i, column := range columns {
				if i > 0 {
					builder.WriteString(", ")
				}
				builder.WriteString(column)
				builder.WriteString(" = ")
				builder.WriteString(dialect.Placeholder(i + 1))
			}
			builder.WriteString(" WHERE ")
			builder.WriteString(quote(pkColumn))
			builder.WriteString(" = ")
			builder.WriteString(dialect.Placeholder(len(columns) + 1))
			args = append(args, id)
		} else {
			builder.WriteString("INSERT INTO ")
			builder.WriteString(quote(schema.Table))
			builder.WriteString(" (")
			builder.WriteString(strings.Join(columns, ", "))
			builder.WriteString(") VALUES (")
			for i := range columns {
				if i > 0 {
					builder.WriteString(", ")
				}
				builder.WriteString(dialect.Placeholder(i + 1))
			}
			builder.WriteString(")")
		}
		_, err = orm.RawExec(ctx, builder.String(), args...)
		return err
	}
	admin.rowValues = func(ctx context.Context, id int64) (map[string]any, error) {
		names := make([]string, 0, len(schema.Fields))
		for _, field := range schema.Fields {
			names = append(names, field.Name)
		}
		records, err := orm.Objects[T]().Filter(pkName, id).Values(ctx, names...)
		if err != nil {
			return nil, err
		}
		if len(records) == 0 {
			return nil, fmt.Errorf("%w: %s with id %d", errs.ErrDoesNotExist, schema.Name, id)
		}
		row := make(map[string]any, len(names))
		for _, field := range schema.Fields {
			row[field.Name] = records[0][field.Column]
		}
		return row, nil
	}
	baseQuery := func(ctx context.Context, query listQuery) (*orm.QuerySet[T], error) {
		base := orm.Objects[T]()
		if hooks.GetQueryset != nil {
			base = hooks.GetQueryset(ctx, base)
		}
		term := strings.TrimSpace(query.Search)
		searchFields := admin.SearchFieldsFor(ctx)
		if term != "" && hooks.GetSearchResults != nil {
			base = hooks.GetSearchResults(ctx, base, term)
		} else if term != "" && len(searchFields) > 0 {
			var condition *orm.QExpr
			for _, token := range searchFields {
				part := searchCondition(token, term)
				if condition == nil {
					condition = part
				} else {
					condition = condition.Or(part)
				}
			}
			base = base.FilterQ(condition)
		}
		for name, raw := range query.Filters {
			if def, custom := query.FilterDefs[name]; custom {
				if hooks.ApplyFilter != nil {
					next, err := hooks.ApplyFilter(ctx, base, name, raw)
					if err != nil {
						return nil, err
					}
					if next != nil {
						base = next
						continue
					}
				}
				if def.Field == "" {
					return nil, fmt.Errorf("admin: custom filter %q has no handler", name)
				}
				field, ok := fields[def.Field]
				if !ok {
					return nil, fmt.Errorf("admin: custom filter %q references unknown field %q", name, def.Field)
				}
				filtered, err := applyFilterValue(base, field, strings.TrimSpace(def.Lookup), raw)
				if err != nil {
					return nil, err
				}
				base = filtered
				continue
			}
			field, ok := fields[name]
			if !ok {
				return nil, fmt.Errorf("admin: filter references unknown field %q", name)
			}
			filtered, err := applyFilterValue(base, field, "", raw)
			if err != nil {
				return nil, err
			}
			base = filtered
		}
		if query.DateField != "" {
			if query.Year > 0 {
				base = base.Filter(query.DateField+"__year", query.Year)
			}
			if query.Year > 0 && query.Month > 0 {
				base = base.Filter(query.DateField+"__month", query.Month)
			}
			if query.Year > 0 && query.Month > 0 && query.Day > 0 {
				base = base.Filter(query.DateField+"__day", query.Day)
			}
		}
		return base, nil
	}
	admin.dateHierarchy = func(ctx context.Context, query listQuery) (*DateHierarchy, error) {
		if options.DateHierarchy == "" {
			return nil, nil
		}
		valuesQuery := query
		valuesQuery.DateField = ""
		base, err := baseQuery(ctx, valuesQuery)
		if err != nil {
			return nil, err
		}
		records, err := base.Values(ctx, options.DateHierarchy)
		if err != nil {
			return nil, err
		}
		hierarchy := &DateHierarchy{
			Field: options.DateHierarchy,
			Year:  query.Year, Month: query.Month, Day: query.Day,
		}
		years := make(map[int]bool)
		months := make(map[int]bool)
		days := make(map[int]bool)
		for _, record := range records {
			stamp, ok := hierarchyDate(record[fields[options.DateHierarchy].Column])
			if !ok {
				continue
			}
			years[stamp.Year()] = true
			if query.Year > 0 && stamp.Year() == query.Year {
				months[int(stamp.Month())] = true
				if query.Month > 0 && int(stamp.Month()) == query.Month {
					days[stamp.Day()] = true
				}
			}
		}
		hierarchy.Years = sortedKeys(years)
		if query.Year > 0 {
			hierarchy.Months = sortedKeys(months)
		}
		if query.Year > 0 && query.Month > 0 {
			hierarchy.Days = sortedKeys(days)
		}
		return hierarchy, nil
	}
	admin.distinctValues = func(ctx context.Context, fieldName string) ([]any, error) {
		field, ok := fields[fieldName]
		if !ok {
			return nil, fmt.Errorf("admin: unknown field %q", fieldName)
		}
		records, err := orm.Objects[T]().Distinct().OrderBy(fieldName).Limit(201).Values(ctx, fieldName)
		if err != nil {
			return nil, err
		}
		values := make([]any, 0, len(records))
		for _, record := range records {
			values = append(values, record[field.Column])
		}
		return values, nil
	}
	admin.listRowsResult = func(ctx context.Context, query listQuery) ([]map[string]any, listResult, error) {
		base, err := baseQuery(ctx, query)
		if err != nil {
			return nil, listResult{}, err
		}
		showFull := options.ShowFullResultCount == nil || *options.ShowFullResultCount
		total := int64(0)
		if showFull {
			total, err = base.Count(ctx)
			if err != nil {
				return nil, listResult{}, err
			}
		}
		order := query.Order
		if order == "" {
			if ordering := admin.OrderingFor(ctx); len(ordering) > 0 {
				order = ordering[0]
			}
		}
		if order != "" {
			base = base.OrderBy(order)
		}
		queryColumns := append([]string(nil), query.Columns...)
		columns := make([]string, 0, len(queryColumns)+len(options.ListSelectRelated)+1)
		for _, name := range queryColumns {
			if _, ok := fields[name]; ok && !containsString(columns, name) {
				columns = append(columns, name)
			}
		}
		for _, name := range options.ListSelectRelated {
			if _, ok := fields[name]; ok && !containsString(columns, name) {
				columns = append(columns, name)
			}
		}
		hasPK := false
		for _, name := range columns {
			if fields[name].PrimaryKey {
				hasPK = true
			}
		}
		if !hasPK {
			columns = append(columns, schema.Fields[0].Name)
		}
		fetchLimit := query.Limit
		if !showFull && fetchLimit > 0 {
			fetchLimit++
		}
		records, err := base.Limit(int64(fetchLimit)).Offset(int64(query.Offset)).Values(ctx, columns...)
		if err != nil {
			return nil, listResult{}, err
		}
		more := false
		if !showFull && fetchLimit > 0 && len(records) > query.Limit {
			more = true
			records = records[:query.Limit]
		}
		rows := make([]map[string]any, 0, len(records))
		for _, record := range records {
			row := make(map[string]any, len(columns)+1)
			for _, name := range queryColumns {
				if field, ok := fields[name]; ok {
					row[name] = record[field.Column]
				} else {
					row[name] = nil
				}
			}
			for _, name := range columns {
				if _, exists := row[name]; !exists {
					row[name] = record[fields[name].Column]
				}
			}
			row["__id"] = record[fields[schema.Fields[0].Name].Column]
			rows = append(rows, row)
		}
		if err := fillComputed(ctx, hooks, pkName, query.Columns, rows); err != nil {
			return nil, listResult{}, err
		}
		result := listResult{Total: total, Counted: showFull}
		if showFull {
			result.More = int64(query.Offset+len(rows)) < total
		} else {
			result.Total = int64(query.Offset + len(rows))
			result.More = more
		}
		return rows, result, nil
	}
	admin.countRows = func(ctx context.Context, query listQuery) (int64, error) {
		base, err := baseQuery(ctx, query)
		if err != nil {
			return 0, err
		}
		return base.Count(ctx)
	}
	admin.listRows = func(ctx context.Context, query listQuery) ([]map[string]any, int64, error) {
		rows, result, err := admin.listRowsResult(ctx, query)
		return rows, result.Total, err
	}

	admin.Options.Actions = append([]Action{{
		Name:                 "delete_selected",
		Label:                "Delete selected",
		LogAction:            "delete",
		RequiresConfirmation: true,
		Permission:           "delete_" + strings.ToLower(schema.Name),
		Run:                  admin.deleteIDs,
	}}, options.Actions...)
	var validateInline func(inline Inline) error
	validateInline = func(inline Inline) error {
		if inline.Extra < 0 {
			return fmt.Errorf("admin: inline %s on %s has a negative Extra", inline.Label, schema.Name)
		}
		if inline.MinNum < 0 || inline.MaxNum < 0 {
			return fmt.Errorf("admin: inline %s on %s has a negative MinNum/MaxNum", inline.Label, schema.Name)
		}
		if inline.MaxNum > 0 && inline.MinNum > inline.MaxNum {
			return fmt.Errorf("admin: inline %s on %s has MinNum greater than MaxNum", inline.Label, schema.Name)
		}
		if len(inline.Nested) > 0 && !inline.editable {
			return fmt.Errorf("admin: inline %s on %s nests child inlines but is not editable", inline.Label, schema.Name)
		}
		for _, child := range inline.Nested {
			if !child.editable || child.renderWithPrefix == nil || child.saveWithPrefix == nil {
				return fmt.Errorf("admin: nested inline %s on %s must be built with EditableInlineFor", child.Label, schema.Name)
			}
			if child.parentField == "" {
				return fmt.Errorf("admin: nested inline %s on %s has no parent field", child.Label, schema.Name)
			}
			field, ok := fieldByName(child.schema, child.parentField)
			if !ok || field.TargetTable != inline.schema.Table {
				return fmt.Errorf("admin: nested inline %s on %s does not point to %s", child.Label, schema.Name, inline.schema.Table)
			}
			if err := validateInline(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, inline := range admin.Options.Inlines {
		if err := validateInline(inline); err != nil {
			return err
		}
	}
	for i := range admin.Options.Inlines {
		bindInlineWithParent(&admin.Options.Inlines[i], schema, site.Prefix())
	}
	site.store(key, admin)
	return nil
}

func findFormField[T any](form *forms.ModelForm[T], name string) *forms.Field {
	for _, field := range form.Fields() {
		if field.Name == name {
			return field
		}
	}
	return nil
}

func searchFieldName(token string) string {
	if len(token) > 0 {
		switch token[0] {
		case '=', '^', '@':
			return token[1:]
		}
	}
	return token
}

func searchCondition(token, term string) *orm.QExpr {
	name := searchFieldName(token)
	suffix := "__icontains"
	if len(token) > 0 {
		switch token[0] {
		case '=':
			suffix = ""
		case '^':
			suffix = "__istartswith"
		}
	}
	return orm.Q(name+suffix, term)
}

// Registered returns every admin in the default site sorted by app and model
// name.
func Registered() []*ModelAdmin {
	return DefaultSite.Registered()
}

func sortAdmins(out []*ModelAdmin) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].AppLabel != out[j].AppLabel {
			return out[i].AppLabel < out[j].AppLabel
		}
		return out[i].Name < out[j].Name
	})
}

// Lookup finds a model admin in the default site by app label and lowercased
// model name.
func Lookup(app, model string) (*ModelAdmin, bool) {
	return DefaultSite.Lookup(app, model)
}

// orderField resolves a changelist column to the model field used for sorting.
func (a *ModelAdmin) orderField(column string) string {
	if mapped := a.Options.DisplayOrderFields[column]; mapped != "" {
		return mapped
	}
	return column
}

// Field returns a schema field by Go name.
func (a *ModelAdmin) Field(name string) (orm.SchemaField, bool) {
	for _, field := range a.Schema.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return orm.SchemaField{}, false
}

// Reset clears the default site registry. It is meant for tests.
func Reset() { DefaultSite.Reset() }

// primaryKeyName returns the Go field name of a model's single primary key.
func primaryKeyName(schema orm.SchemaModel) string {
	for _, field := range schema.Fields {
		if field.PrimaryKey {
			return field.Name
		}
	}
	if len(schema.PrimaryKey) == 1 {
		for _, field := range schema.Fields {
			if field.Column == schema.PrimaryKey[0] {
				return field.Name
			}
		}
	}
	return "ID"
}

func rawIDWidget(_ context.Context, values []string, name, id string) string {
	value := ""
	if len(values) > 0 {
		value = values[0]
	}
	return `<input type="text" id="` + html.EscapeString(id) + `" name="` + html.EscapeString(name) + `" value="` + html.EscapeString(value) + `">`
}
