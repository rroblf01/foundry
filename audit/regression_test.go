package audit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

func TestListOrdersAndFiltersByInstant(t *testing.T) {
	log := testLog(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC)
	for _, offset := range []time.Duration{0, 100 * time.Millisecond, 120 * time.Millisecond} {
		if _, err := log.Record(ctx, Entry{Action: offset.String(), CreatedAt: base.Add(offset)}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := log.List(ctx, Filter{Since: base})
	if err != nil || len(items) != 3 || items[0].Action != "120ms" || items[2].Action != "0s" {
		t.Fatalf("items = %+v, %v", items, err)
	}
	items, err = log.List(ctx, Filter{Until: base.Add(100 * time.Millisecond)})
	if err != nil || len(items) != 1 {
		t.Fatalf("until = %+v, %v", items, err)
	}
}

func TestMiddlewareRecordsAfterClientDisconnects(t *testing.T) {
	log := testLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	handler := Middleware(log, MiddlewareOptions{IgnoreForwardedFor: true, OnError: func(err error) { t.Error(err) }})(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { cancel() }))
	request := httptest.NewRequest(http.MethodDelete, "/users/1", nil).WithContext(ctx)
	request.Header.Set("X-Forwarded-For", "203.0.113.9")
	request.RemoteAddr = "192.0.2.1:1234"
	handler.ServeHTTP(httptest.NewRecorder(), request)
	items, err := log.List(context.Background(), Filter{})
	if err != nil || len(items) != 1 || items[0].IP != "192.0.2.1" {
		t.Fatalf("items = %+v, %v", items, err)
	}
}

type ddlRecorder struct {
	db.DB
	statements []string
}

type mysqlDialect struct{ db.Dialect }

func (mysqlDialect) Name() string { return "mysql" }

func (r *ddlRecorder) Dialect() db.Dialect { return mysqlDialect{r.DB.Dialect()} }

func (r *ddlRecorder) Exec(_ context.Context, statement string, _ ...any) (db.Result, error) {
	r.statements = append(r.statements, statement)
	return db.Result{}, nil
}

func TestInstallUsesMySQLSyntax(t *testing.T) {
	recorder := &ddlRecorder{DB: testLog(t).DB}
	if err := NewLog(recorder).Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	ddl := strings.Join(recorder.statements, "\n")
	for _, unsupported := range []string{"AUTOINCREMENT", "DEFAULT ''", "INDEX IF NOT EXISTS"} {
		if strings.Contains(ddl, unsupported) {
			t.Errorf("MySQL DDL contains %q:\n%s", unsupported, ddl)
		}
	}
	if len(recorder.statements) != 4 || !strings.Contains(ddl, "AUTO_INCREMENT") {
		t.Fatalf("DDL = %s", ddl)
	}
}
