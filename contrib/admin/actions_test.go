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

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
)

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
