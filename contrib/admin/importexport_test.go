package admin

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type importExportItem struct {
	orm.Model
	Title     string `foundry:"CharField,max_length=120"`
	Views     int    `foundry:"IntegerField,default=0"`
	Published bool   `foundry:"BooleanField,default=false"`
}

func (importExportItem) Meta() orm.Meta {
	return orm.Meta{TableName: "admin_import_export_items", Ordering: []string{"ID"}}
}

func init() { _ = orm.TryRegister[importExportItem]() }

func setupImportExport(t *testing.T) (*sqlite.DB, context.Context) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_import_export_items (
		id INTEGER PRIMARY KEY, title TEXT NOT NULL, views INTEGER NOT NULL DEFAULT 0, published INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	return connection, ctx
}

func TestExportAndImportCSV(t *testing.T) {
	_, ctx := setupImportExport(t)
	for _, item := range []*importExportItem{
		{Title: "First", Views: 3, Published: true},
		{Title: "Second", Views: 0},
	} {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	items, err := orm.Objects[importExportItem]().OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var exported bytes.Buffer
	if err := ExportCSV(ctx, &exported, items); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(exported.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || strings.Join(rows[0], ",") != "id,title,views,published" {
		t.Fatalf("exported rows = %v", rows)
	}
	if rows[1][1] != "First" || rows[1][3] != "true" || rows[2][3] != "false" {
		t.Fatalf("exported values = %v", rows)
	}

	input := "title,views,published\nThird,7,true\n,1,false\n"
	result, err := ImportCSV[importExportItem](ctx, strings.NewReader(input), ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != 1 || result.Skipped != 1 || len(result.Errors) != 1 || result.Errors[0].Row != 2 {
		t.Fatalf("import result = %+v", result)
	}
	created, err := orm.Objects[importExportItem]().Filter("Title", "Third").First(ctx)
	if err != nil || created.Views != 7 || !created.Published {
		t.Fatalf("created = %+v, %v", created, err)
	}

	updateCSV := "id,title,views,published\n" + itoa(created.ID) + ",Third Updated,9,false\n"
	dryRun, err := ImportCSV[importExportItem](ctx, strings.NewReader(updateCSV), ImportOptions{Update: true, DryRun: true})
	if err != nil || dryRun.Updated != 1 {
		t.Fatalf("dry run = %+v, %v", dryRun, err)
	}
	unchanged, _ := orm.Objects[importExportItem]().Get(ctx, "ID", created.ID)
	if unchanged.Title != "Third" {
		t.Fatal("dry run modified the row")
	}
	updated, err := ImportCSV[importExportItem](ctx, strings.NewReader(updateCSV), ImportOptions{Update: true})
	if err != nil || updated.Updated != 1 {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	reloaded, _ := orm.Objects[importExportItem]().Get(ctx, "ID", created.ID)
	if reloaded.Title != "Third Updated" || reloaded.Views != 9 || reloaded.Published {
		t.Fatalf("reloaded = %+v", reloaded)
	}
	// StopOnError stops after the first invalid row.
	stopped, err := ImportCSV[importExportItem](ctx, strings.NewReader("title,views\n,1\nvalid,2\n"), ImportOptions{StopOnError: true})
	if err != nil || stopped.Skipped != 1 || stopped.Created != 0 {
		t.Fatalf("stop on error = %+v, %v", stopped, err)
	}
	if _, err := ImportCSV[importExportItem](ctx, strings.NewReader(""), ImportOptions{}); err == nil {
		t.Fatal("empty CSV accepted")
	}
}

func itoa(value int64) string { return strconv.FormatInt(value, 10) }

func TestImportExportHandlers(t *testing.T) {
	_, ctx := setupImportExport(t)
	if err := orm.Create(ctx, &importExportItem{Title: "Handler", Views: 2}); err != nil {
		t.Fatal(err)
	}
	exportHandler := ExportCSVHandler[importExportItem]("items.csv", nil)
	recorder := httptest.NewRecorder()
	exportHandler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/export/", nil)})
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Disposition"), "items.csv") {
		t.Fatalf("export handler = %d headers=%v body=%s", recorder.Code, recorder.Header(), recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "Handler") {
		t.Fatalf("export body = %q", recorder.Body.String())
	}
	importHandler := ImportCSVHandler[importExportItem](ImportOptions{})
	request := httptest.NewRequest(http.MethodPost, "/import/", strings.NewReader("title,views,published\nImported,4,true\n"))
	request.Header.Set("Content-Type", "text/csv")
	importRecorder := httptest.NewRecorder()
	importHandler(importRecorder, &web.Request{Request: request})
	if importRecorder.Code != http.StatusOK {
		t.Fatalf("import handler = %d %s", importRecorder.Code, importRecorder.Body.String())
	}
	var result ImportResult
	if err := json.Unmarshal(importRecorder.Body.Bytes(), &result); err != nil || result.Created != 1 {
		t.Fatalf("import response = %s, %v", importRecorder.Body.String(), err)
	}
	bad := htptestRecorder()
	importHandler(bad, &web.Request{Request: htptestRequest(http.MethodGet, "/import/")})
	if bad.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET import = %d", bad.Code)
	}
	if _, err := orm.Objects[importExportItem]().Filter("Title", "Imported").First(ctx); err != nil {
		t.Fatalf("imported row missing: %v", err)
	}
}

func htptestRecorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }
func htptestRequest(method, target string) *http.Request {
	return httptest.NewRequest(method, target, nil)
}
