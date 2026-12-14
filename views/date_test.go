package views

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type datePost struct {
	orm.Model
	Title     string    `foundry:"CharField,max_length=100"`
	Published time.Time `foundry:"DateTimeField"`
}

func (datePost) Meta() orm.Meta { return orm.Meta{TableName: "date_posts", Ordering: []string{"ID"}} }

func init() { _ = orm.TryRegister[datePost]() }

func dateFixture(t *testing.T) (context.Context, *datePost, *datePost, *datePost) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "dates.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE date_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, published TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	posts := []*datePost{
		{Title: "jan", Published: time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)},
		{Title: "feb", Published: time.Date(2024, 2, 20, 10, 0, 0, 0, time.UTC)},
		{Title: "next", Published: time.Date(2025, 3, 10, 10, 0, 0, 0, time.UTC)},
	}
	for _, post := range posts {
		if err := orm.Create(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, posts[0], posts[1], posts[2]
}

func dateRequest(params map[string]string) *web.Request {
	return &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil), Params: params}
}

func datePostQueryset() func(*web.Request) *orm.QuerySet[datePost] {
	return func(*web.Request) *orm.QuerySet[datePost] { return orm.Objects[datePost]() }
}

func TestArchiveIndexView(t *testing.T) {
	dateFixture(t)
	engine := testEngine(t)
	engine.Parse("archive.html", `{% for d in date_list %}{{ d.Year }},{% endfor %}{{ latest.Title }}`)
	handler := ArchiveIndexView(ArchiveIndexViewOptions[datePost]{
		DateViewOptions: DateViewOptions[datePost]{
			Template: "archive.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true,
		},
	})
	recorder := httptest.NewRecorder()
	handler(recorder, dateRequest(nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "2024,2025,next" {
		t.Fatalf("body = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestYearMonthDayArchiveViews(t *testing.T) {
	dateFixture(t)
	engine := testEngine(t)
	engine.Parse("year.html", `{{ year }}|{% for d in date_list %}{{ d.Month }},{% endfor %}|{% for p in object_list %}{{ p.Title }},{% endfor %}`)
	engine.Parse("month.html", `{{ year }}-{{ month }}|{% for d in date_list %}{{ d.Day }},{% endfor %}|{% for p in object_list %}{{ p.Title }},{% endfor %}`)
	engine.Parse("day.html", `{{ year }}-{{ month }}-{{ day }}|{% for p in object_list %}{{ p.Title }},{% endfor %}`)
	year := YearArchiveView(YearArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "year.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true,
	}})
	recorder := httptest.NewRecorder()
	year(recorder, dateRequest(map[string]string{"year": "2024"}))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "2024|1,2,|jan,feb," {
		t.Fatalf("year = %d %q", recorder.Code, recorder.Body.String())
	}
	month := MonthArchiveView(MonthArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "month.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true,
	}})
	recorder = httptest.NewRecorder()
	month(recorder, dateRequest(map[string]string{"year": "2024", "month": "1"}))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "2024-1|15,|jan," {
		t.Fatalf("month = %d %q", recorder.Code, recorder.Body.String())
	}
	day := DayArchiveView(DayArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "day.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true,
	}})
	recorder = httptest.NewRecorder()
	day(recorder, dateRequest(map[string]string{"year": "2024", "month": "2", "day": "20"}))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "2024-2-20|feb," {
		t.Fatalf("day = %d %q", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	year(recorder, dateRequest(map[string]string{"year": "2023"}))
	if recorder.Code != http.StatusOK {
		t.Fatalf("empty year = %d", recorder.Code)
	}
	yearStrict := YearArchiveView(YearArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "year.html", Queryset: datePostQueryset(), DateField: "Published",
	}})
	recorder = httptest.NewRecorder()
	yearStrict(recorder, dateRequest(map[string]string{"year": "2023"}))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("strict empty year = %d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	day(recorder, dateRequest(map[string]string{"year": "2024", "month": "2", "day": "31"}))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid day = %d", recorder.Code)
	}
}

func TestTodayArchiveView(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "today.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE date_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, published TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := orm.Create(ctx, &datePost{Title: "today", Published: now}); err != nil {
		t.Fatal(err)
	}
	engine := testEngine(t)
	engine.Parse("today.html", `{{ year }}-{{ month }}-{{ day }}|{% for p in object_list %}{{ p.Title }},{% endfor %}`)
	handler := TodayArchiveView(TodayArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "today.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true,
	}})
	recorder := httptest.NewRecorder()
	handler(recorder, dateRequest(nil))
	want := strconv.Itoa(now.Year()) + "-" + strconv.Itoa(int(now.Month())) + "-" + strconv.Itoa(now.Day()) + "|today,"
	if recorder.Code != http.StatusOK || recorder.Body.String() != want {
		t.Fatalf("today = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestDateDetailView(t *testing.T) {
	_, first, _, _ := dateFixture(t)
	engine := testEngine(t)
	engine.Parse("detail.html", `{{ object.Title }}|{{ year }}-{{ month }}-{{ day }}`)
	handler := DateDetailView(DateDetailViewOptions[datePost]{
		Template: "detail.html", Queryset: datePostQueryset(), DateField: "Published",
	})
	recorder := httptest.NewRecorder()
	handler(recorder, dateRequest(map[string]string{"year": "2024", "month": "1", "day": "15", "id": strconv.FormatInt(first.ID, 10)}))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "jan|2024-1-15" {
		t.Fatalf("detail = %d %q", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler(recorder, dateRequest(map[string]string{"year": "2024", "month": "1", "day": "16", "id": strconv.FormatInt(first.ID, 10)}))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("mismatched date = %d", recorder.Code)
	}
}

func TestAllowFuture(t *testing.T) {
	dateFixture(t)
	engine := testEngine(t)
	engine.Parse("future.html", `{{ year }}|{% for p in object_list %}{{ p.Title }},{% endfor %}`)
	handler := YearArchiveView(YearArchiveViewOptions[datePost]{DateViewOptions: DateViewOptions[datePost]{
		Template: "future.html", Queryset: datePostQueryset(), DateField: "Published", AllowEmpty: true, AllowFuture: true,
	}})
	recorder := httptest.NewRecorder()
	handler(recorder, dateRequest(map[string]string{"year": "2025"}))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "next") {
		t.Fatalf("future = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestRedirectView(t *testing.T) {
	handler := RedirectView(RedirectViewOptions{
		Target: func(r *web.Request) string {
			if r.Param("slug") == "" {
				return "/fallback/"
			}
			return "/posts/" + r.Param("slug") + "/"
		},
		Permanent: true,
	})
	recorder := httptest.NewRecorder()
	handler(recorder, dateRequest(map[string]string{"slug": "hello"}))
	if recorder.Code != http.StatusMovedPermanently || recorder.Header().Get("Location") != "/posts/hello/" {
		t.Fatalf("redirect = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	recorder = httptest.NewRecorder()
	handler(recorder, dateRequest(nil))
	if recorder.Code != http.StatusMovedPermanently || recorder.Header().Get("Location") != "/fallback/" {
		t.Fatalf("fallback = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	if code := func() int {
		rec := httptest.NewRecorder()
		RedirectView(RedirectViewOptions{Target: func(*web.Request) string { return "" }})(rec, dateRequest(nil))
		return rec.Code
	}(); code != http.StatusNotFound {
		t.Fatalf("empty redirect = %d", code)
	}
}
