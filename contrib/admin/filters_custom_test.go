package admin

import (
	"context"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type customFilterItem struct {
	orm.Model
	Name    string    `foundry:"CharField,max_length=100"`
	Status  string    `foundry:"CharField,max_length=20,choices=draft:Draft|published:Published"`
	Score   int       `foundry:"IntegerField"`
	Created time.Time `foundry:"DateTimeField"`
	Body    string    `foundry:"TextField"`
}

func (customFilterItem) Meta() orm.Meta {
	return orm.Meta{TableName: "custom_filter_items", Ordering: []string{"ID"}}
}

func init() { _ = orm.TryRegister[customFilterItem]() }

func newCustomFilterHarness(t *testing.T, options Options, hooks TypedHooks[customFilterItem]) (http.Handler, *http.Cookie, context.Context) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "custom-filters.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE custom_filter_items (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		status TEXT NOT NULL,
		score INTEGER NOT NULL,
		created TEXT NOT NULL,
		body TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateSuperuser(ctx, "root", "root@example.com", "pw"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	items := []*customFilterItem{
		{Name: "Alpha", Status: "draft", Score: 10, Created: now, Body: "alpha body"},
		{Name: "Beta", Status: "published", Score: 20, Created: now.AddDate(0, 0, -3), Body: "beta body"},
		{Name: "Gamma", Status: "published", Score: 30, Created: time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC), Body: "gamma body"},
	}
	for _, item := range items {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	site := NewSite("Custom filters")
	site.BasePath = "/filters/"
	if err := RegisterWith[customFilterItem](site, options, hooks); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	handler := manager.Middleware(auth.Middleware(web.Include("filters/", site.URLs())))
	cookie := loginAt(t, handler, "/filters/login/", "root", "pw")
	return handler, cookie, ctx
}

func TestTypedAndCustomChangelistFilters(t *testing.T) {
	custom := []Filter{
		{Name: "min_score", Title: "Minimum score", Field: "Score", Lookup: "gte", Input: "number"},
		{Name: "name_query", Title: "Name contains", Field: "Name", Lookup: "icontains", Input: "text"},
		{Name: "exact_day", Title: "Exact day", Field: "Created", Input: "date"},
		{Name: "bucket", Title: "Score bucket", Choices: func(ctx context.Context) ([]FilterChoice, error) {
			return []FilterChoice{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}, nil
		}},
	}
	options := Options{
		VerboseName:      "Custom filter items",
		ListDisplay:      []string{"ID", "Name", "Status", "Score", "Created"},
		ListDisplayLinks: []string{"Name"},
		ListFilter:       []string{"Status", "Created", "Name", "Body"},
		CustomFilters:    custom,
		GetCustomFilters: func(ctx context.Context) []Filter {
			return append(append([]Filter(nil), custom...), Filter{
				Name: "dynamic", Title: "Dynamic name", Field: "Name", Input: "text",
			})
		},
	}
	hooks := TypedHooks[customFilterItem]{
		ApplyFilter: func(ctx context.Context, qs *orm.QuerySet[customFilterItem], name, value string) (*orm.QuerySet[customFilterItem], error) {
			if name != "bucket" {
				return nil, nil
			}
			if value == "low" {
				return qs.Filter("Score__lt", 25), nil
			}
			if value == "high" {
				return qs.Filter("Score__gte", 25), nil
			}
			return qs, nil
		},
	}
	handler, cookie, _ := newCustomFilterHarness(t, options, hooks)
	base := "/filters/admin/customfilteritem/"

	all := request(handler, http.MethodGet, base, cookie)
	if all.Code != http.StatusOK {
		t.Fatalf("changelist = %d: %s", all.Code, all.Body.String())
	}
	body := all.Body.String()
	for _, want := range []string{
		`<select class="filter-select" data-auto-submit="1" name="Status" aria-label="Status">`,
		`<select class="filter-select" data-auto-submit="1" name="Created" aria-label="Created">`,
		`value="today"`,
		`<select class="filter-select" data-auto-submit="1" name="Name" aria-label="Name">`,
		`<option value="Alpha">Alpha</option>`,
		`<option value="Beta">Beta</option>`,
		`<input type="text" class="filter-text" name="Body" aria-label="Body"`,
		`<input type="number" class="filter-text" name="min_score" aria-label="Minimum score"`,
		`<input type="text" class="filter-text" name="name_query" aria-label="Name contains"`,
		`<input type="date" class="filter-text" name="exact_day" aria-label="Exact day"`,
		`<select class="filter-select" data-auto-submit="1" name="bucket" aria-label="Score bucket">`,
		`>All</option>`,
		`<input type="text" class="filter-text" name="dynamic" aria-label="Dynamic name"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("changelist missing %q:\n%s", want, body)
		}
	}

	cases := []struct {
		query  string
		status int
		want   []string
		reject []string
	}{
		{"?Status=published", http.StatusOK, []string{"Beta", "Gamma"}, []string{">Alpha</a>"}},
		{"?Name=Beta", http.StatusOK, []string{"Beta"}, []string{">Alpha</a>", ">Gamma</a>"}},
		{"?Created=today", http.StatusOK, []string{"Alpha"}, []string{">Beta</a>", ">Gamma</a>"}},
		{"?Created=past7", http.StatusOK, []string{"Alpha", "Beta"}, []string{">Gamma</a>"}},
		{"?Created=2020-01-02", http.StatusOK, []string{"Gamma"}, []string{">Alpha</a>", ">Beta</a>"}},
		{"?min_score=20", http.StatusOK, []string{"Beta", "Gamma"}, []string{">Alpha</a>"}},
		{"?name_query=alp", http.StatusOK, []string{"Alpha"}, []string{">Beta</a>", ">Gamma</a>"}},
		{"?exact_day=2020-01-02", http.StatusOK, []string{"Gamma"}, []string{">Alpha</a>", ">Beta</a>"}},
		{"?bucket=low", http.StatusOK, []string{"Alpha", "Beta"}, []string{">Gamma</a>"}},
		{"?bucket=high", http.StatusOK, []string{"Gamma"}, []string{">Alpha</a>", ">Beta</a>"}},
		{"?dynamic=Beta", http.StatusOK, []string{"Beta"}, []string{">Alpha</a>", ">Gamma</a>"}},
		{"?min_score=abc", http.StatusBadRequest, nil, nil},
		{"?Created=not-a-date", http.StatusBadRequest, nil, nil},
		{"?exact_day=2020-13-40", http.StatusBadRequest, nil, nil},
	}
	for _, test := range cases {
		recorder := request(handler, http.MethodGet, base+test.query, cookie)
		if recorder.Code != test.status {
			t.Errorf("%s = %d, want %d: %s", test.query, recorder.Code, test.status, recorder.Body.String())
			continue
		}
		if test.status != http.StatusOK {
			continue
		}
		page := recorder.Body.String()
		for _, want := range test.want {
			if !strings.Contains(page, ">"+want+"</a>") {
				t.Errorf("%s missing row %q", test.query, want)
			}
		}
		for _, reject := range test.reject {
			if strings.Contains(page, reject) {
				t.Errorf("%s unexpectedly contains %q", test.query, reject)
			}
		}
	}

	filtered := request(handler, http.MethodGet, base+"?Status=published&min_score=20", cookie).Body.String()
	match := regexp.MustCompile(`href="([^"]*)" aria-label="Clear filters"`).FindStringSubmatch(filtered)
	if len(match) != 2 {
		t.Fatalf("clear filters link missing: %s", filtered)
	}
	if strings.Contains(match[1], "Status") || strings.Contains(match[1], "min_score") {
		t.Errorf("clear filters link kept active filters: %s", match[1])
	}
}

func TestCustomFilterValidation(t *testing.T) {
	cases := []struct {
		name    string
		options Options
		hooks   TypedHooks[customFilterItem]
		want    string
	}{
		{"empty name", Options{CustomFilters: []Filter{{Name: "  "}}}, TypedHooks[customFilterItem]{}, "empty Name"},
		{"unknown field", Options{CustomFilters: []Filter{{Name: "x", Field: "Missing"}}}, TypedHooks[customFilterItem]{}, "unknown field"},
		{"no handler", Options{CustomFilters: []Filter{{Name: "x"}}}, TypedHooks[customFilterItem]{}, "ApplyFilter"},
		{"bad input", Options{CustomFilters: []Filter{{Name: "x", Field: "Name", Input: "color"}}}, TypedHooks[customFilterItem]{}, "Input"},
		{"bad lookup", Options{CustomFilters: []Filter{{Name: "x", Field: "Name", Lookup: "bad lookup"}}}, TypedHooks[customFilterItem]{}, "Lookup"},
		{"duplicate custom", Options{CustomFilters: []Filter{{Name: "x", Field: "Name"}, {Name: "x", Field: "Score"}}}, TypedHooks[customFilterItem]{}, "repeats"},
		{"collides with list filter", Options{ListFilter: []string{"Name"}, CustomFilters: []Filter{{Name: "Name", Field: "Name"}}}, TypedHooks[customFilterItem]{}, "both ListFilter and CustomFilters"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			site := NewSite("Validation")
			err := RegisterWith[customFilterItem](site, test.options, test.hooks)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
	// A filter without Field is accepted when the typed hook can handle it.
	site := NewSite("Hook filter")
	hooks := TypedHooks[customFilterItem]{
		ApplyFilter: func(_ context.Context, qs *orm.QuerySet[customFilterItem], _, _ string) (*orm.QuerySet[customFilterItem], error) {
			return qs, nil
		},
	}
	if err := RegisterWith[customFilterItem](site, Options{CustomFilters: []Filter{{Name: "custom"}}}, hooks); err != nil {
		t.Fatalf("hook-backed custom filter registration = %v", err)
	}
}

func TestDateFilterRangeBoundaries(t *testing.T) {
	now := time.Date(2026, 7, 15, 13, 30, 0, 0, time.UTC)
	start, end, ok := dateFilterRange("today", now)
	if !ok || !start.Equal(time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("today = %v .. %v", start, end)
	}
	start, end, ok = dateFilterRange("past7", now)
	if !ok || !start.Equal(time.Date(2026, 7, 9, 0, 0, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("past7 = %v .. %v", start, end)
	}
	start, end, ok = dateFilterRange("month", now)
	if !ok || !start.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) || !end.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month = %v .. %v", start, end)
	}
	start, end, ok = dateFilterRange("year", now)
	if !ok || !start.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) || !end.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("year = %v .. %v", start, end)
	}
	if _, _, ok := dateFilterRange("bogus", now); ok {
		t.Fatal("unknown keyword resolved a range")
	}
}

func TestCustomFilterInvalidDynamicDefinition(t *testing.T) {
	options := Options{
		ListDisplay: []string{"ID", "Name"},
		GetCustomFilters: func(ctx context.Context) []Filter {
			return []Filter{{Name: "bad", Field: "Missing"}}
		},
	}
	handler, cookie, _ := newCustomFilterHarness(t, options, TypedHooks[customFilterItem]{})
	recorder := request(handler, http.MethodGet, "/filters/admin/customfilteritem/", cookie)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("invalid dynamic filter = %d", recorder.Code)
	}
}
