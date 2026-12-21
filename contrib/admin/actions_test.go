package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestDynamicActionHooksAndSelectionCounter(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "dynamic-actions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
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
	first := adminItem{Name: "First", Active: true}
	second := adminItem{Name: "Second", Active: true}
	if err := orm.Create(ctx, &first); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &second); err != nil {
		t.Fatal(err)
	}
	var archived []int64
	var virtual []int64
	site := NewSite("Dynamic actions")
	site.BasePath = "/dynactions/"
	err = RegisterOn[adminItem](site, Options{
		VerboseName: "Items",
		ListDisplay: []string{"Name"},
		GetActions: func(ctx context.Context) []Action {
			return []Action{ActionFunc("archive", "Archive selected", func(_ context.Context, ids []int64) error {
				archived = append(archived, ids...)
				return nil
			}, ActionLog("change", "Archived"))}
		},
		GetAction: func(ctx context.Context, name string) (Action, bool) {
			if name != "virtual" {
				return Action{}, false
			}
			return ActionFunc("virtual", "Virtual", func(_ context.Context, ids []int64) error {
				virtual = append(virtual, ids...)
				return nil
			}, ActionLog("change", "Virtual")), true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("dynactions/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/dynactions/login/", "root", "pw")
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	target := "/dynactions/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"

	list := request(handler, http.MethodGet, target, cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("changelist = %d: %s", list.Code, list.Body.String())
	}
	body := list.Body.String()
	for _, want := range []string{
		`<option value="archive">Archive selected</option>`,
		`class="action-counter"`,
		`data-total="2"`,
		`0 of 2 selected`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dynamic changelist missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, `value="delete_selected"`) {
		t.Error("static action leaked into dynamic GetActions result")
	}

	post := func(values url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	archive := post(url.Values{
		"action":    {"archive"},
		"_selected": {strconv.FormatInt(first.ID, 10), strconv.FormatInt(second.ID, 10)},
	})
	if archive.Code != http.StatusFound {
		t.Fatalf("archive status = %d: %s", archive.Code, archive.Body.String())
	}
	if len(archived) != 2 {
		t.Fatalf("archived ids = %v", archived)
	}
	runVirtual := post(url.Values{
		"action":    {"virtual"},
		"_selected": {strconv.FormatInt(first.ID, 10)},
	})
	if runVirtual.Code != http.StatusFound {
		t.Fatalf("virtual status = %d: %s", runVirtual.Code, runVirtual.Body.String())
	}
	if len(virtual) != 1 || virtual[0] != first.ID {
		t.Fatalf("virtual ids = %v", virtual)
	}
	blocked := post(url.Values{
		"action":    {"delete_selected"},
		"_selected": {strconv.FormatInt(first.ID, 10)},
	})
	if blocked.Code != http.StatusBadRequest {
		t.Fatalf("GetActions should replace static delete_selected, got %d", blocked.Code)
	}
}

func TestActionConfirmationPreservesChangelistQuery(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Filtered action", true)
	base := "/admin/admin/adminitem/"
	query := "Active=true&q=Filtered"
	confirmation := do(handler, http.MethodPost, base+"?"+query, cookie, url.Values{
		"action":    {"delete_selected"},
		"_selected": {strconv.FormatInt(item.ID, 10)},
	})
	if confirmation.Code != http.StatusOK {
		t.Fatalf("confirmation = %d: %s", confirmation.Code, confirmation.Body.String())
	}
	body := confirmation.Body.String()
	if !strings.Contains(body, `action="`+base+`?Active=true&amp;q=Filtered"`) {
		t.Fatalf("confirmation form did not preserve the changelist query:\n%s", body)
	}
	if !strings.Contains(body, `href="`+base+`?Active=true&amp;q=Filtered"`) {
		t.Fatalf("confirmation cancel link did not preserve the changelist query:\n%s", body)
	}
	confirmed := do(handler, http.MethodPost, base+"?"+query, cookie, url.Values{
		"action":    {"delete_selected"},
		"_selected": {strconv.FormatInt(item.ID, 10)},
		"confirm":   {"yes"},
	})
	if confirmed.Code != http.StatusFound {
		t.Fatalf("confirmed = %d: %s", confirmed.Code, confirmed.Body.String())
	}
	location := confirmed.Header().Get("Location")
	if !strings.Contains(location, "Active=true") || !strings.Contains(location, "q=Filtered") {
		t.Fatalf("redirect lost the changelist query: %q", location)
	}
}

func TestActionFuncAndBatching(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "actions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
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
	first := adminItem{Name: "First", Active: true}
	second := adminItem{Name: "Second", Active: true}
	if err := orm.Create(ctx, &first); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &second); err != nil {
		t.Fatal(err)
	}
	var batches [][]int64
	action := ActionFunc("mark", "Mark", func(_ context.Context, ids []int64) error {
		batches = append(batches, append([]int64(nil), ids...))
		return nil
	}, ActionBatchSize(1), ActionLog("change", "Marked"))
	if action.BatchSize != 1 || action.Label != "Mark" || action.LogMessage != "Marked" {
		t.Fatalf("action = %+v", action)
	}
	site := NewSite("Actions")
	site.BasePath = "/actions/"
	if err := RegisterOn[adminItem](site, Options{
		VerboseName: "Items",
		ListDisplay: []string{"Name"},
		Actions:     []Action{action},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("actions/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/actions/login/", "root", "pw")
	form := url.Values{
		"action":    {"mark"},
		"_selected": {strconv.FormatInt(first.ID, 10), strconv.FormatInt(second.ID, 10)},
	}
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	target := "/actions/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("action status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if len(batches) != 2 || len(batches[0]) != 1 || len(batches[1]) != 1 {
		t.Fatalf("batches = %v", batches)
	}
}
