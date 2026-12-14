package admin

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
)

type hierarchyItem struct {
	orm.Model
	Title   string    `foundry:"CharField,max_length=100"`
	Created time.Time `foundry:"DateTimeField"`
}

func (hierarchyItem) Meta() orm.Meta {
	return orm.Meta{TableName: "hierarchy_items", Ordering: []string{"id"}}
}

func init() {
	_ = orm.TryRegister[hierarchyItem]()
	if err := Register[hierarchyItem](Options{
		VerboseName:   "Hierarchy items",
		ListDisplay:   []string{"Title", "Created"},
		DateHierarchy: "Created",
		Ordering:      []string{"ID"},
	}); err != nil {
		panic(err)
	}
}

func seedHierarchy(t *testing.T) {
	t.Helper()
	items := []*hierarchyItem{
		{Title: "Old", Created: time.Date(2025, 1, 15, 10, 0, 0, 0, time.UTC)},
		{Title: "Feb early", Created: time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC)},
		{Title: "Feb late", Created: time.Date(2026, 2, 5, 10, 0, 0, 0, time.UTC)},
		{Title: "March", Created: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)},
	}
	for _, item := range items {
		if err := orm.Create(handlerContext(t), item); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDateHierarchyNavigation(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	seedHierarchy(t)

	initial := do(handler, http.MethodGet, "/admin/admin/hierarchyitem/", cookie, nil)
	if initial.Code != http.StatusOK {
		t.Fatalf("initial = %d", initial.Code)
	}
	body := initial.Body.String()
	if !strings.Contains(body, "Created__year=2025") || !strings.Contains(body, "Created__year=2026") {
		t.Fatalf("year links missing: %q", body)
	}
	for _, title := range []string{"Old", "Feb early", "Feb late", "March"} {
		if !strings.Contains(body, title) {
			t.Errorf("initial page is missing %q", title)
		}
	}
	if strings.Contains(body, "Created__month=") {
		t.Error("month links should only appear after selecting a year")
	}

	year := do(handler, http.MethodGet, "/admin/admin/hierarchyitem/?Created__year=2026", cookie, nil)
	if year.Code != http.StatusOK {
		t.Fatalf("year = %d", year.Code)
	}
	body = year.Body.String()
	if !strings.Contains(body, "<strong>2026</strong>") || !strings.Contains(body, "Created__year=2025") {
		t.Error("selected year is not highlighted or other years are missing")
	}
	if strings.Contains(body, "Old") {
		t.Error("previous year row leaked into the year filter")
	}
	if !strings.Contains(body, "Created__month=2") || !strings.Contains(body, "Created__month=3") {
		t.Fatalf("month links missing: %q", body)
	}
	if strings.Contains(body, "Created__day=") {
		t.Error("day links should only appear after selecting a month")
	}

	month := do(handler, http.MethodGet, "/admin/admin/hierarchyitem/?Created__year=2026&Created__month=2", cookie, nil)
	if month.Code != http.StatusOK {
		t.Fatalf("month = %d", month.Code)
	}
	body = month.Body.String()
	if !strings.Contains(body, "Feb early") || !strings.Contains(body, "Feb late") || strings.Contains(body, ">March</a></td>") {
		t.Fatalf("month filtering = %q", body)
	}
	if !strings.Contains(body, "Created__day=3") || !strings.Contains(body, "Created__day=5") {
		t.Fatalf("day links missing: %q", body)
	}
	if !strings.Contains(body, "<strong>February</strong>") {
		t.Error("selected month is not highlighted")
	}

	day := do(handler, http.MethodGet, "/admin/admin/hierarchyitem/?Created__year=2026&Created__month=2&Created__day=5", cookie, nil)
	if day.Code != http.StatusOK {
		t.Fatalf("day = %d", day.Code)
	}
	body = day.Body.String()
	if !strings.Contains(body, "Feb late") || strings.Contains(body, "Feb early") {
		t.Fatalf("day filtering = %q", body)
	}
	if !strings.Contains(body, "<strong>5</strong>") {
		t.Error("selected day is not highlighted")
	}
}

func TestDateHierarchyInvalidParameters(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	seedHierarchy(t)
	for _, target := range []string{
		"/admin/admin/hierarchyitem/?Created__month=2",
		"/admin/admin/hierarchyitem/?Created__year=2026&Created__month=13",
		"/admin/admin/hierarchyitem/?Created__year=2026&Created__month=2&Created__day=31",
		"/admin/admin/hierarchyitem/?Created__year=bad",
	} {
		recorder := do(handler, http.MethodGet, target, cookie, nil)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", target, recorder.Code)
		}
	}
}

type invalidHierarchyItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=10"`
}

func (invalidHierarchyItem) Meta() orm.Meta {
	return orm.Meta{TableName: "invalid_hierarchy_items"}
}

func init() { _ = orm.TryRegister[invalidHierarchyItem]() }

func TestDateHierarchyValidation(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{DateHierarchy: "Missing"}, "unknown field"},
		{Options{DateHierarchy: "Title"}, "is not a date"},
	}
	for _, test := range cases {
		err := Register[invalidHierarchyItem](test.options)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
