package admin

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/checks"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

func TestAdminSystemChecks(t *testing.T) {
	results := checks.Run(context.Background(), &conf.Settings{}, "admin")
	if len(results) != 0 {
		for _, result := range results {
			t.Errorf("unexpected admin check %s", result.String())
		}
	}
}

func TestAdminChecksForNewOptions(t *testing.T) {
	schema, err := orm.SchemaFor[adminOptionItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoptionitem"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:        []string{"Name", "Name"},
			DateHierarchy:      "Name__x",
			ListDisplayLinks:   []string{"Name", "Note", "Name"},
			SortableBy:         []string{"Note", "Note"},
			RadioFields:        []string{"Name", "Name"},
			ListFilter:         []string{"Name", "Name", ""},
			SearchFields:       []string{"Name", "Name", "", "-Name", "Name__", "Name"},
			Fields:             []string{"Name", "Name"},
			Exclude:            []string{"Name", "Name", "Note"},
			ReadOnlyFields:     []string{"Name", "Name", "Note"},
			ListEditable:       []string{"Name", "Name", "ID"},
			ListSelectRelated:  []string{"Name", "Name"},
			RawIdFields:        []string{"Name", "Name"},
			AutocompleteFields: []string{"Name", "Name"},
			FilterHorizontal:   []string{"Name", "Name"},
			FilterVertical:     []string{"Name", "Name"},
			PrepopulatedFields: map[string][]string{"Missing": {"Name"}, "Note": {"Name"}, "ID": {"Name"}, "Name": {"Name", "Name"}, "": {"Name"}, "Note2": {}},
			Actions: []Action{
				{Name: "dup", Label: "First", Run: func(context.Context, []int64) error { return nil }},
				{Name: "dup", Label: "Second", Run: func(context.Context, []int64) error { return nil }},
				{Name: "broken"},
				{Name: "   "},
				{Name: "bad name"},
				{Name: "label1", Label: "Same", Run: func(context.Context, []int64) error { return nil }},
				{Name: "label2", Label: "Same", Run: func(context.Context, []int64) error { return nil }},
				{Name: "badlog", Label: "Bad log", LogAction: "bogus", Run: func(context.Context, []int64) error { return nil }},
				{Name: "batch", Label: "Batch", BatchSize: -1, Run: func(context.Context, []int64) error { return nil }},
				{Name: "badperm", Label: "Bad perm", Permission: "bad perm", Run: func(context.Context, []int64) error { return nil }},
				{Name: "spaces", Label: "   ", Run: func(context.Context, []int64) error { return nil }},
				{Name: "logspace", Label: "Log space", LogAction: "change", LogMessage: "   ", Run: func(context.Context, []int64) error { return nil }},
				{Name: "del", Label: "Delete", LogAction: "delete", Run: func(context.Context, []int64) error { return nil }},
			},
			Inlines: []Inline{{Label: "bad", Extra: -1, MinNum: 3, MaxNum: 2}, {Label: "bad"}, {Label: "negative", MinNum: -1, MaxNum: -1}, {Label: "empty", editable: true}, {Label: "badperm", Permission: "bad perm"}, {Label: "   "}, {Label: "many", Extra: 5, MaxNum: 2}},
			Fieldsets: []Fieldset{
				{Name: "Dup", Fields: []Field{{Name: "Name"}}},
				{Name: "Dup", Fields: []Field{{Name: "Name"}}},
				{Name: "Empty"},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := map[string]bool{}
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E133", "admin.E134", "admin.E135", "admin.E136", "admin.E138", "admin.E139", "admin.E140", "admin.E141", "admin.E142", "admin.E143", "admin.E144", "admin.E145",
		"admin.E146", "admin.E147", "admin.E148", "admin.E149", "admin.E150", "admin.E151",
		"admin.E152", "admin.E153", "admin.E154", "admin.E155", "admin.E156", "admin.E157",
		"admin.E158", "admin.E159", "admin.E160", "admin.E161", "admin.E162", "admin.E163", "admin.E164", "admin.E165", "admin.E166", "admin.E168",
		"admin.E169", "admin.E170", "admin.E171", "admin.E172", "admin.E173", "admin.E175",
		"admin.E177", "admin.E178", "admin.E179", "admin.E180", "admin.E181", "admin.E182",
		"admin.E183", "admin.E184", "admin.E185", "admin.E187", "admin.E189",
		"admin.E190", "admin.E191", "admin.E192", "admin.E193", "admin.E194", "admin.E195", "admin.E196",
		"admin.E197", "admin.E198", "admin.E199", "admin.E200", "admin.E201", "admin.E202", "admin.E203",
		"admin.E205", "admin.E206"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminRelationListEditableCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminNote]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checknotelisteditable"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"Body"},
			ListEditable: []string{"Item"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E167" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E167 in %v", results)
	}
}

func TestAdminRelationSearchFieldCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminNote]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checknoterelationsearch"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:        []string{"Body"},
			SearchFields:       []string{"Item", "Item__Missing", "Item__Name__Deep"},
			ListFilter:         []string{"Body"},
			ListEditable:       []string{"Body"},
			PrepopulatedFields: map[string][]string{"Body": {"Item"}},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E204", "admin.E207", "admin.E208", "admin.E210", "admin.E212", "admin.E218"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminM2MFilterAndSearchChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminPost]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkpostm2mfilter"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"Title"},
			ListFilter:   []string{"Tags"},
			SearchFields: []string{"Tags"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E221", "admin.E222"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

type checkLeaf struct {
	orm.Model
	Name string `foundry:"CharField,max_length=20"`
}

type checkMid struct {
	orm.Model
	Leaf orm.FK[checkLeaf] `foundry:"ForeignKey,on_delete=CASCADE"`
}

type checkRoot struct {
	orm.Model
	Mid orm.FK[checkMid] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func init() {
	_ = orm.TryRegister[checkLeaf]()
	_ = orm.TryRegister[checkMid]()
	_ = orm.TryRegister[checkRoot]()
}

func TestAdminRelationTargetAndSearchPathChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkRoot]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkrootrelationtarget"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"Mid"},
			ListFilter:   []string{"Mid"},
			SearchFields: []string{"Mid__Leaf"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E223", "admin.E224"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

type adminJSONItem struct {
	orm.Model
	Data map[string]any `foundry:"JSONField,null"`
}

func (adminJSONItem) Meta() orm.Meta { return orm.Meta{TableName: "admin_json_items"} }

func init() { _ = orm.TryRegister[adminJSONItem]() }

func TestAdminJSONFieldChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminJSONItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkjsonfilters"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"Data"},
			ListFilter:   []string{"Data"},
			SearchFields: []string{"Data", "Data__name"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E225", "admin.E226", "admin.E230"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

type checkJSONRoot struct {
	orm.Model
	Item orm.FK[adminJSONItem] `foundry:"ForeignKey,on_delete=CASCADE"`
}

type adminUniqueDate struct {
	orm.Model
	Day time.Time `foundry:"DateField,unique"`
}

func init() {
	_ = orm.TryRegister[checkJSONRoot]()
	_ = orm.TryRegister[adminUniqueDate]()
}

func TestAdminNestedJSONSearchCheck(t *testing.T) {
	schema, err := orm.SchemaFor[checkJSONRoot]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkjsonrootsearch"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"Item"},
			SearchFields: []string{"Item__Data"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E231" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E231 in %v", results)
	}
}

func TestAdminUniqueAndDateHierarchyChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminUniqueDate]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkuniquedate"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:   []string{"ID", "Day"},
			ListEditable:  []string{"Day"},
			DateHierarchy: "Day",
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E232", "admin.E233"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminDisplayMetadataChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkRoot]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdisplaymetadata"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:       []string{"ID"},
			ListSelectRelated: []string{"Mid"},
			DisplayLabels:     map[string]string{"Ghost": "Ghost"},
			DisplayFuncs: map[string]func(context.Context, any) string{
				"Phantom": func(context.Context, any) string { return "" },
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E234", "admin.E235", "admin.E236"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminOverrideAndPageSizeChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkLeaf]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridepagesize"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{"NoSuchThing": {}},
			ListPerPage:    -1,
			ListMaxShowAll: -2,
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E237", "admin.E238", "admin.E239"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminOrderingChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminPost]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkordering"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Title"},
			Ordering:    []string{"", "Missing", "Tags", "-Title__nulls_first"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E240", "admin.E241", "admin.E242"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSortableFieldsetChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkLeaf]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checksortablefieldset"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name", "Ghost"},
			SortableBy:  []string{"Ghost"},
			Fieldsets: []Fieldset{{
				Name:   "  ",
				Fields: []Field{{Name: "  "}},
			}},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E243", "admin.E244", "admin.E245"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminInlineOptionChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkRoot]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[checkMid]("Root")
	inline.Style = "grid"
	inline.ShowChangeLink = true
	inline.CanDelete = true
	key := "admin/checkinlineoptions"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Mid"},
			Inlines:     []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E246", "admin.E247", "admin.E248"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminListDisplayActionInlineChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkLeaf]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[checkMid]("Root")
	inline.Extra = 1
	key := "admin/checklistactioninline"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name", "Ghost"},
			Actions: []Action{{
				Name:      "archive",
				Label:     "Archive",
				LogAction: "add",
				Run:       func(context.Context, []int64) error { return nil },
			}},
			Inlines: []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E249", "admin.E250", "admin.E251"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminCheckCatalog(t *testing.T) {
	source, err := os.ReadFile("checks.go")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`admin\.E[0-9]+`)
	collect := func(data []byte) map[string]bool {
		out := make(map[string]bool)
		for _, match := range pattern.FindAllString(string(data), -1) {
			out[match] = true
		}
		return out
	}
	want := collect(source)
	doc, err := os.ReadFile("../../docs/admin_checks.md")
	if err != nil {
		t.Fatal(err)
	}
	got := collect(doc)
	var missing, extra []string
	for id := range want {
		if !got[id] {
			missing = append(missing, id)
		}
	}
	for id := range got {
		if !want[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("docs/admin_checks.md is missing: %s", strings.Join(missing, ", "))
	}
	if len(extra) > 0 {
		t.Errorf("docs/admin_checks.md documents unknown checks: %s", strings.Join(extra, ", "))
	}
}

func TestAdminDisplayInlineLimitChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkLeaf]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[checkMid]("Root")
	inline.MinNum = 1
	inline.MaxNum = 2
	key := "admin/checkdisplayinlinelimits"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			VerboseName:       "  ",
			ListDisplay:       []string{"ID", "Name"},
			EmptyValueDisplay: "  ",
			ListPerPage:       10,
			ListMaxShowAll:    5,
			Inlines:           []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E252", "admin.E253", "admin.E254", "admin.E255", "admin.E256"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSearchOperatorAndCustomInlineChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	custom := CustomInline(CustomInlineOptions{
		Label:    "Custom",
		Editable: true,
		Render:   func(*web.Request, int64) (string, error) { return "", nil },
		Save:     func(context.Context, *web.Request, int64) error { return nil },
	})
	custom.ShowChangeLink = true
	key := "admin/checksearchoperatorcustominline"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"@Active"},
			Inlines:      []Inline{custom},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E257", "admin.E258"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminOverrideDisplayInlineChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[checkMid]("Root")
	inline.fields = []string{"Leaf", "Leaf"}
	key := "admin/checkoverridedisplayinline"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name", "Active"},
			ReadOnlyFields: []string{"Name"},
			Exclude:        []string{"Active"},
			DisplayFuncs:   map[string]func(context.Context, any) string{"Name": nil},
			FieldOverrides: map[string]FieldOverride{"Name": {}, "Active": {}},
			Inlines:        []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E259", "admin.E260", "admin.E261", "admin.E262", "admin.E263"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminM2MDisplayChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminPost]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkm2mdisplay"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:      []string{"ID", "Title", "Tags"},
			ListDisplayLinks: []string{"Tags"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E264", "admin.E265"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

type checkEditableFields struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=20"`
	Hidden string `foundry:"CharField,max_length=20,editable=false"`
	Doc    string `foundry:"FileField,max_length=200"`
	Image  string `foundry:"ImageField,max_length=200"`
}

func init() { _ = orm.TryRegister[checkEditableFields]() }

func TestAdminListEditableFileChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkEditableFields]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checklisteditablefiles"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name", "Hidden", "Doc", "Image"},
			ListEditable: []string{"Hidden", "Doc", "Image"},
			ListFilter:   []string{"Doc", "Image"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E266", "admin.E267", "admin.E268"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSearchLookupAndInlinePermissionChecks(t *testing.T) {
	schema, err := orm.SchemaFor[checkLeaf]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[checkMid]("Root")
	inline.Permission = "change_othermodel"
	key := "admin/checksearchlookupinlinepermission"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"Name__icontains"},
			Inlines:      []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E269", "admin.E270"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminActionPermissionTargetChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkactionpermissiontarget"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Actions: []Action{
				{Name: "purge", Label: "Purge", Permission: "delete_othermodel",
					Run: func(context.Context, []int64) error { return nil }},
				{Name: "archive", Label: "Archive", Permission: "custom_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E271", "admin.E272"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminDisplayEditableConflictCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdisplayeditableconflict"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			ListEditable: []string{"Name"},
			DisplayFuncs: map[string]func(context.Context, any) string{
				"Name": func(context.Context, any) string { return "custom" },
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E273" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E273 in %v", results)
	}
}

func TestAdminShowAllAndListEditableOverrideChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkshowalllisteditableoverride"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name"},
			ListEditable:   []string{"Name"},
			ListPerPage:    10,
			ListMaxShowAll: 10,
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"class": "custom"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E274", "admin.E275"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminPlainSearchAndFixedInlineChecks(t *testing.T) {
	schema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := EditableInlineFor[editableNote]("Item", "Body")
	inline.MinNum = 1
	inline.MaxNum = 1
	inline.CanDelete = true
	key := "admin/checkplainsearchfixedinline"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"Active"},
			Inlines:      []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E276", "admin.E277"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminReadOnlyOutsideFormChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	fieldsKey := "admin/checkreadonlyoutsidefields"
	DefaultSite.store(fieldsKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    fieldsKey,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name"},
			Fields:         []string{"Name"},
			ReadOnlyFields: []string{"Created"},
		},
	})
	defer DefaultSite.remove(fieldsKey)
	fieldsetsKey := "admin/checkreadonlyoutsidefieldsets"
	DefaultSite.store(fieldsetsKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    fieldsetsKey,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name"},
			ReadOnlyFields: []string{"Created"},
			Fieldsets: []Fieldset{{
				Name:   "Main",
				Fields: []Field{{Name: "Name"}},
			}},
		},
	})
	defer DefaultSite.remove(fieldsetsKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E278", "admin.E279"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminInlineParentAndEmptyChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[adminNote]("Item", "Item", "Body")
	key := "admin/checkinlineparentempty"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Inlines:     []Inline{inline, {Label: "Empty"}},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E280", "admin.E281"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldsetWhitespaceMetadataChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkfieldsetwhitespace"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Fieldsets: []Fieldset{{
				Name:        "Main",
				Classes:     "  ",
				Description: "  ",
				Fields: []Field{{
					Name:        "Name",
					Classes:     "  ",
					Description: "  ",
				}},
			}},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E282", "admin.E283", "admin.E284", "admin.E285"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminDisplayLabelAndAttributeChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdisplaylabelattributes"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:   []string{"ID", "Name"},
			DisplayLabels: map[string]string{"Name": "  "},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"": "x", "bad attr": "y"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E286", "admin.E287", "admin.E288"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminPrepopulatedNonTextSourceCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkprepopulatednontext"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			PrepopulatedFields: map[string][]string{
				"Name": {"Active"},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E289" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E289 in %v", results)
	}
}

func TestAdminFieldOverrideEventHandlerCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideeventhandler"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"onclick": "alert(1)"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E290" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E290 in %v", results)
	}
}

func TestAdminFieldOverrideJavascriptURLCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridejavascripturl"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"href": "javascript:alert(1)"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E291" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E291 in %v", results)
	}
}

func TestAdminFieldOverrideDangerousValuesChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridedangerousvalues"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{
					"href":  "vbscript:msgbox(1)",
					"style": "width:expression(alert(1))",
				}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E292", "admin.E293"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminRawJSONListDisplayCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminJSONItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkrawjsonlistdisplay"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Data"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E294" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E294 in %v", results)
	}
}

func TestAdminFieldOverrideSVGAndSrcdocChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridesvgsrcdoc"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{
					"href":   "data:image/svg+xml,<svg/>",
					"srcdoc": "<script>alert(1)</script>",
				}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E295", "admin.E296"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminReadOnlyInlineStyleCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[adminNote]("Item", "Body")
	inline.Style = "tabular"
	key := "admin/checkreadonlyinlinestyle"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Inlines:     []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E298" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E298 in %v", results)
	}
}

func TestAdminFieldOverrideFormBindingChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideformbinding"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{
					"name":  "other",
					"type":  "hidden",
					"value": "x",
				}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E299", "admin.E300", "admin.E301"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideIDAndAriaChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideidaria"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"id": "other", "aria-label": "  "}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E302", "admin.E303"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideDisabledAttributeChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridedisabledattrs"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{
					"disabled": "disabled",
					"required": "required",
					"readonly": "readonly",
				}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E304", "admin.E305"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSortableDisplayAndRelationChecks(t *testing.T) {
	itemSchema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	displayKey := "admin/checksortabledisplayfunc"
	DefaultSite.store(displayKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   itemSchema.Name,
		Key:    displayKey,
		Schema: itemSchema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			SortableBy:  []string{"Name"},
			DisplayFuncs: map[string]func(context.Context, any) string{
				"Name": func(context.Context, any) string { return "custom" },
			},
		},
	})
	defer DefaultSite.remove(displayKey)
	noteSchema, err := orm.SchemaFor[adminNote]()
	if err != nil {
		t.Fatal(err)
	}
	relationKey := "admin/checksortablerelation"
	DefaultSite.store(relationKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   noteSchema.Name,
		Key:    relationKey,
		Schema: noteSchema,
		Options: Options{
			ListDisplay: []string{"Item", "Body"},
			SortableBy:  []string{"Item"},
		},
	})
	defer DefaultSite.remove(relationKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E306", "admin.E307"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSortableUnsupportedFieldChecks(t *testing.T) {
	jsonSchema, err := orm.SchemaFor[adminJSONItem]()
	if err != nil {
		t.Fatal(err)
	}
	jsonKey := "admin/checksortablejson"
	DefaultSite.store(jsonKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   jsonSchema.Name,
		Key:    jsonKey,
		Schema: jsonSchema,
		Options: Options{
			ListDisplay: []string{"ID", "Data"},
			SortableBy:  []string{"Data"},
		},
	})
	defer DefaultSite.remove(jsonKey)
	noteSchema, err := orm.SchemaFor[adminNote]()
	if err != nil {
		t.Fatal(err)
	}
	textKey := "admin/checksortabletext"
	DefaultSite.store(textKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   noteSchema.Name,
		Key:    textKey,
		Schema: noteSchema,
		Options: Options{
			ListDisplay: []string{"Item", "Body"},
			SortableBy:  []string{"Body"},
		},
	})
	defer DefaultSite.remove(textKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E308", "admin.E309"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminActionLogPermissionChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkactionlogpermission"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Actions: []Action{
				{Name: "purge", Label: "Purge", LogAction: "delete", Permission: "view_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
				{Name: "archive", Label: "Archive", LogAction: "change", Permission: "delete_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
				{Name: "create", Label: "Create", LogAction: "add", Permission: "change_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E310", "admin.E311", "admin.E314"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminInlinePermissionPrefixCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := InlineFor[adminNote]("Item", "Body")
	inline.Permission = "delete_adminnote"
	key := "admin/checkinlinepermissionprefix"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Inlines:     []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E312" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E312 in %v", results)
	}
}

func TestAdminInlineEditablePermissionChecks(t *testing.T) {
	editableSchema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	editableInline := EditableInlineFor[editableNote]("Item", "Body")
	editableInline.Permission = "view_editablenote"
	editableKey := "admin/checkinlineeditablepermission"
	DefaultSite.store(editableKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   editableSchema.Name,
		Key:    editableKey,
		Schema: editableSchema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Inlines:     []Inline{editableInline},
		},
	})
	defer DefaultSite.remove(editableKey)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E313" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E313 in %v", results)
	}
}

func TestAdminActionDefaultLogPermissionChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkactiondefaultlogpermission"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Actions: []Action{
				{Name: "create", Label: "Create", Permission: "add_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
				{Name: "purge", Label: "Purge", Permission: "delete_adminitem",
					Run: func(context.Context, []int64) error { return nil }},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E315", "admin.E316"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminLargePaginationChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checklargepagination"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:    []string{"ID", "Name"},
			ListPerPage:    5000,
			ListMaxShowAll: 200000,
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E317", "admin.E318"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFixedInlineExtraRowsCheck(t *testing.T) {
	schema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	inline := EditableInlineFor[editableNote]("Item", "Body")
	inline.Extra = 1
	inline.MinNum = 1
	inline.MaxNum = 1
	key := "admin/checkfixedinlineextra"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Inlines:     []Inline{inline},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E319" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E319 in %v", results)
	}
}

func TestAdminEmptyDisplayLabelCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkemptydisplaylabel"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay:   []string{"ID", "Name"},
			DisplayLabels: map[string]string{"Name": ""},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E320" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E320 in %v", results)
	}
}

type checkDurationItem struct {
	orm.Model
	Wait time.Duration `foundry:"DurationField"`
}

func init() { _ = orm.TryRegister[checkDurationItem]() }

func TestAdminDurationFilterCheck(t *testing.T) {
	schema, err := orm.SchemaFor[checkDurationItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdurationfilter"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Wait"},
			ListFilter:  []string{"Wait"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E321" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E321 in %v", results)
	}
}

func TestAdminDateFilterCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdatefilter"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			ListFilter:  []string{"Created"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E322" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E322 in %v", results)
	}
}

func TestAdminExactDateAndDurationSearchChecks(t *testing.T) {
	durationSchema, err := orm.SchemaFor[checkDurationItem]()
	if err != nil {
		t.Fatal(err)
	}
	durationKey := "admin/checkexactdurationsearch"
	DefaultSite.store(durationKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   durationSchema.Name,
		Key:    durationKey,
		Schema: durationSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "Wait"},
			SearchFields: []string{"=Wait"},
		},
	})
	defer DefaultSite.remove(durationKey)
	dateSchema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	dateKey := "admin/checkexactdatesearch"
	DefaultSite.store(dateKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   dateSchema.Name,
		Key:    dateKey,
		Schema: dateSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"=Created"},
		},
	})
	defer DefaultSite.remove(dateKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E323", "admin.E324"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminSortableDurationAndFileChecks(t *testing.T) {
	durationSchema, err := orm.SchemaFor[checkDurationItem]()
	if err != nil {
		t.Fatal(err)
	}
	durationKey := "admin/checksortableduration"
	DefaultSite.store(durationKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   durationSchema.Name,
		Key:    durationKey,
		Schema: durationSchema,
		Options: Options{
			ListDisplay: []string{"ID", "Wait"},
			SortableBy:  []string{"Wait"},
		},
	})
	defer DefaultSite.remove(durationKey)
	fileSchema, err := orm.SchemaFor[checkEditableFields]()
	if err != nil {
		t.Fatal(err)
	}
	fileKey := "admin/checksortablefile"
	DefaultSite.store(fileKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   fileSchema.Name,
		Key:    fileKey,
		Schema: fileSchema,
		Options: Options{
			ListDisplay: []string{"ID", "Doc"},
			SortableBy:  []string{"Doc"},
		},
	})
	defer DefaultSite.remove(fileKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E325", "admin.E326"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminExactBooleanAndFileSearchChecks(t *testing.T) {
	itemSchema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	booleanKey := "admin/checkexactbooleansesearch"
	DefaultSite.store(booleanKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   itemSchema.Name,
		Key:    booleanKey,
		Schema: itemSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"=Active"},
		},
	})
	defer DefaultSite.remove(booleanKey)
	fileSchema, err := orm.SchemaFor[checkEditableFields]()
	if err != nil {
		t.Fatal(err)
	}
	fileKey := "admin/checkexactfilesearch"
	DefaultSite.store(fileKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   fileSchema.Name,
		Key:    fileKey,
		Schema: fileSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "Doc"},
			SearchFields: []string{"=Doc"},
		},
	})
	defer DefaultSite.remove(fileKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E327", "admin.E328"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

type checkTimeItem struct {
	orm.Model
	At time.Time `foundry:"TimeField"`
}

func init() { _ = orm.TryRegister[checkTimeItem]() }

func TestAdminTimeAndNumericExactChecks(t *testing.T) {
	timeSchema, err := orm.SchemaFor[checkTimeItem]()
	if err != nil {
		t.Fatal(err)
	}
	timeKey := "admin/checktimeeditable"
	DefaultSite.store(timeKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   timeSchema.Name,
		Key:    timeKey,
		Schema: timeSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "At"},
			ListEditable: []string{"At"},
		},
	})
	defer DefaultSite.remove(timeKey)
	itemSchema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	numericKey := "admin/checknumericexactsearch"
	DefaultSite.store(numericKey, &ModelAdmin{
		Site:   DefaultSite,
		Name:   itemSchema.Name,
		Key:    numericKey,
		Schema: itemSchema,
		Options: Options{
			ListDisplay:  []string{"ID", "Name"},
			SearchFields: []string{"=ID"},
		},
	})
	defer DefaultSite.remove(numericKey)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	if !ids["admin.E330"] {
		t.Errorf("missing admin.E330 in %v", results)
	}
	if ids["admin.E329"] {
		t.Errorf("admin.E329 must not be emitted now that TimeField is supported: %v", results)
	}
}

func TestAdminDeleteActionPermissionCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkdeleteactionpermission"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			Actions: []Action{{
				Name:                 "purge",
				Label:                "Purge",
				LogAction:            "delete",
				RequiresConfirmation: true,
				Run:                  func(context.Context, []int64) error { return nil },
			}},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E331" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E331 in %v", results)
	}
}

func TestAdminFieldOverrideWhitespaceValuesChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridewhitespacevalues"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"class": "  ", "placeholder": "  "}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E332", "admin.E333"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideTitleAltChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverridetitlealt"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name": {Attrs: map[string]string{"title": "  ", "alt": "  "}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E334", "admin.E335"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideRoleAndTabIndexChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideroletabindex"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name":    {Attrs: map[string]string{"role": "  "}},
				"Active":  {Attrs: map[string]string{"tabindex": "3"}},
				"Created": {Attrs: map[string]string{"tabindex": "later"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E336", "admin.E337", "admin.E338"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideARIAReferenceChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideariareferences"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name":    {Attrs: map[string]string{"aria-describedby": "  "}},
				"Active":  {Attrs: map[string]string{"aria-labelledby": ""}},
				"Created": {Attrs: map[string]string{"aria-hidden": "yes"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E339", "admin.E340", "admin.E341"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminFieldOverrideInputHintChecks(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkoverrideinputhints"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			FieldOverrides: map[string]FieldOverride{
				"Name":    {Attrs: map[string]string{"inputmode": "phone"}},
				"Active":  {Attrs: map[string]string{"autocomplete": "  "}},
				"Created": {Attrs: map[string]string{"dir": "sideways"}},
			},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	ids := make(map[string]bool)
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"admin.E342", "admin.E343", "admin.E344"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestAdminUnknownListFilterFieldCheck(t *testing.T) {
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	key := "admin/checkunknownlistfilterfield"
	DefaultSite.store(key, &ModelAdmin{
		Site:   DefaultSite,
		Name:   schema.Name,
		Key:    key,
		Schema: schema,
		Options: Options{
			ListDisplay: []string{"ID", "Name"},
			ListFilter:  []string{"Missing"},
		},
	})
	defer DefaultSite.remove(key)
	results := runAdminChecks(context.Background(), nil)
	found := false
	for _, result := range results {
		if result.ID == "admin.E345" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing admin.E345 in %v", results)
	}
}

func TestAdminParityMatrix(t *testing.T) {
	data, err := os.ReadFile("../../docs/admin_parity.md")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := os.ReadFile("../../docs/admin_checks.md")
	if err != nil {
		t.Fatal(err)
	}
	known := make(map[string]bool)
	for _, match := range regexp.MustCompile(`admin\.E\d+`).FindAllString(string(catalog), -1) {
		known[match] = true
	}
	statusCounts := make(map[string]int)
	rows := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "| `admin.") {
			continue
		}
		columns := strings.Split(line, "|")
		if len(columns) < 6 {
			t.Fatalf("malformed parity row: %q", line)
		}
		rows++
		status := strings.TrimSpace(columns[4])
		statusCounts[status]++
		for _, reference := range regexp.MustCompile(`E\d{3}`).FindAllString(columns[3], -1) {
			if !known["admin."+reference] {
				t.Errorf("parity row %s references missing check admin.%s", strings.TrimSpace(columns[1]), reference)
			}
		}
	}
	if rows != 83 {
		t.Errorf("parity rows = %d, want 83", rows)
	}
	want := map[string]int{"covered": 36, "typed": 35, "divergence": 5, "n/a": 7}
	for status, count := range want {
		if statusCounts[status] != count {
			t.Errorf("status %q = %d, want %d", status, statusCounts[status], count)
		}
	}
}

func TestAdminSurfaceAudit(t *testing.T) {
	data, err := os.ReadFile("../../docs/parity_audit.md")
	if err != nil {
		t.Fatal(err)
	}
	areaCounts := make(map[string]int)
	statusCounts := make(map[string]int)
	rows := 0
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "| A") {
			continue
		}
		columns := strings.Split(line, "|")
		if len(columns) < 6 {
			t.Fatalf("malformed surface row: %q", line)
		}
		area := strings.TrimSpace(columns[1])
		if len(area) != 2 || area[0] != 'A' {
			continue
		}
		rows++
		areaCounts[area]++
		statusCounts[strings.TrimSpace(columns[3])]++
		if strings.TrimSpace(columns[4]) == "" {
			t.Errorf("surface row %s has no evidence", strings.TrimSpace(columns[2]))
		}
	}
	if rows != 64 {
		t.Errorf("surface rows = %d, want 64", rows)
	}
	wantStatus := map[string]int{
		"implemented":  50,
		"alternative":  4,
		"partial":      3,
		"out of scope": 7,
	}
	for status, want := range wantStatus {
		if statusCounts[status] != want {
			t.Errorf("status %q = %d, want %d", status, statusCounts[status], want)
		}
	}
	for _, area := range []string{"A2", "A3", "A4", "A5"} {
		if areaCounts[area] == 0 {
			t.Errorf("area %s has no audited options", area)
		}
	}
}
