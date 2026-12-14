package orm

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/db/sqlite"
)

type exprAuthor struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (exprAuthor) Meta() Meta { return Meta{TableName: "expr_authors", Ordering: []string{"id"}} }

type exprPost struct {
	Model
	Title   string         `foundry:"CharField,max_length=100"`
	Views   int            `foundry:"IntegerField"`
	Created time.Time      `foundry:"DateTimeField"`
	Author  FK[exprAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (exprPost) Meta() Meta { return Meta{TableName: "expr_posts", Ordering: []string{"id"}} }

func exprFixture(t *testing.T) (context.Context, *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "expressions.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() { restore(); connection.Close() })
	for _, statement := range []string{
		`CREATE TABLE expr_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE expr_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, views INTEGER NOT NULL, created TEXT NOT NULL, author_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := TryRegister[exprAuthor](); err != nil {
		t.Fatal(err)
	}
	if err := TryRegister[exprPost](); err != nil {
		t.Fatal(err)
	}
	alice := &exprAuthor{Name: "Alice"}
	bob := &exprAuthor{Name: "Bob"}
	for _, author := range []*exprAuthor{alice, bob} {
		if err := Create(ctx, author); err != nil {
			t.Fatal(err)
		}
	}
	posts := []*exprPost{
		{Title: "a1", Views: 5, Created: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "a2", Views: 20, Created: time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "b1", Views: 10, Created: time.Date(2026, 2, 20, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: bob, ID: bob.ID}},
	}
	for _, post := range posts {
		if err := Create(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, connection
}

func TestCaseCastCoalesceFuncSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Case(When(Q("Views__gte", 10), "high")).Otherwise("low"), "band"),
		As(Cast(F("Views"), "TEXT"), "views_text"),
		As(Coalesce(F("Title"), "missing"), "title"),
		As(Func("UPPER", F("Title")), "upper"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	bands := make([]string, 0, 3)
	for _, row := range rows {
		bands = append(bands, row["band"].(string))
		if row["title"] == "" || row["upper"] == "" {
			t.Fatalf("row = %+v", row)
		}
	}
	sort.Strings(bands)
	if bands[0] != "high" || bands[1] != "high" || bands[2] != "low" {
		t.Fatalf("bands = %v", bands)
	}
}

func TestSubqueryWithOuterRefSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	subquery := Subquery[exprPost]{
		Query: Objects[exprPost]().Filter("Author", OuterRef{Column: "id"}).OrderBy("-Views"),
		Field: "Views",
	}
	rows, err := Objects[exprAuthor]().AnnotateExpressions(ctx, As(subquery, "max_views"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	values := make([]int64, 0, 2)
	for _, row := range rows {
		values = append(values, row["max_views"].(int64))
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if values[0] != 10 || values[1] != 20 {
		t.Fatalf("values = %v", values)
	}
}

func TestWindowFunctionsAndTruncSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Cast(F("Title"), "TEXT"), "title"),
		As(RowNumber().PartitionBy("Author").OrderByWindow("-Views"), "rn"),
		As(WindowFunc("SUM", F("Views")).PartitionBy("Author"), "total"),
		As(Lag(F("Views"), 1).PartitionBy("Author").OrderByWindow("Views"), "previous"),
		As(Trunc("Created", "month"), "month"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	byTitle := make(map[string]map[string]any)
	for _, row := range rows {
		byTitle[row["title"].(string)] = row
	}
	if byTitle["a2"]["rn"] != int64(1) || byTitle["a1"]["rn"] != int64(2) || byTitle["b1"]["rn"] != int64(1) {
		t.Fatalf("row numbers = %+v", byTitle)
	}
	if byTitle["a1"]["total"] != float64(25) || byTitle["b1"]["total"] != float64(10) {
		t.Fatalf("totals = %+v", byTitle)
	}
	if byTitle["a1"]["previous"] != nil || byTitle["a2"]["previous"] != int64(5) {
		t.Fatalf("lag = %+v", byTitle)
	}
	month, ok := byTitle["a2"]["month"].(time.Time)
	if !ok || month.Month() != time.February || month.Day() != 1 {
		t.Fatalf("trunc = %#v", byTitle["a2"]["month"])
	}
}

func TestRegexAndDateLookupsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	if count, err := Objects[exprPost]().Filter("Title__regex", "^a[12]$").Count(ctx); err != nil || count != 2 {
		t.Fatalf("regex count = %d, %v", count, err)
	}
	if count, err := Objects[exprPost]().Filter("Title__iregex", "^A1$").Count(ctx); err != nil || count != 1 {
		t.Fatalf("iregex count = %d, %v", count, err)
	}
	cases := []struct {
		lookup string
		value  any
		want   int64
	}{
		{"Created__month", 2, 2},
		{"Created__hour", 10, 3},
		{"Created__quarter", 1, 3},
		{"Created__iso_year", 2026, 3},
		{"Created__day_of_year", 10, 1},
		{"Created__iso_week", 2, 1},
	}
	for _, test := range cases {
		count, err := Objects[exprPost]().Filter(test.lookup, test.value).Count(ctx)
		if err != nil || count != test.want {
			t.Errorf("%s = %d, %v; want %d", test.lookup, count, err, test.want)
		}
	}
	if count, err := Objects[exprPost]().Filter("Created__date", time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)).Count(ctx); err != nil || count != 1 {
		t.Errorf("date lookup = %d, %v", count, err)
	}
}

func TestScalarFunctionsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("Views").AnnotateExpressions(ctx,
		As(Func("SUBSTR", F("Title"), 1, 1), "initial"),
		As(Func("REPLACE", F("Title"), "a", "x"), "replaced"),
		As(Func("CONCAT", F("Title"), "-", F("Views")), "concat"),
		As(Func("ROUND", F("Views"), 0), "rounded"),
		As(Func("POWER", F("Views"), 2), "power"),
		As(Func("MOD", F("Views"), 3), "mod"),
		As(Func("NULLIF", F("Views"), 10), "nullif"),
		As(Func("GREATEST", F("Views"), 10), "greatest"),
		As(Func("LEAST", F("Views"), 10), "least"),
		As(Func("INITCAP", F("Title")), "initcap"),
		As(Func("REVERSE", F("Title")), "reverse"),
		As(Func("LPAD", F("Title"), 4, "x"), "lpad"),
		As(Func("RPAD", F("Title"), 4, "x"), "rpad"),
		As(Func("TRIM", F("Title")), "trim"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	byTitle := make(map[string]map[string]any)
	for _, row := range rows {
		byTitle[fmt.Sprint(row["concat"])[:2]] = row
	}
	first := byTitle["a1"]
	if first["initial"] != "a" || first["replaced"] != "x1" || first["concat"] != "a1-5" {
		t.Fatalf("string functions = %+v", first)
	}
	if fmt.Sprint(first["rounded"]) != "5" || fmt.Sprint(first["power"]) != "25" || fmt.Sprint(first["mod"]) != "2" {
		t.Fatalf("numeric functions = %+v", first)
	}
	if first["nullif"] != int64(5) || fmt.Sprint(first["greatest"]) != "10" || fmt.Sprint(first["least"]) != "5" {
		t.Fatalf("comparison functions = %+v", first)
	}
	if first["initcap"] != "A1" || first["reverse"] != "1a" || first["lpad"] != "xxa1" || first["rpad"] != "a1xx" || first["trim"] != "a1" {
		t.Fatalf("text functions = %+v", first)
	}
	if byTitle["b1"]["nullif"] != nil {
		t.Fatalf("nullif = %+v", byTitle["b1"])
	}
}

func TestAdditionalWindowAndTruncSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("Views").AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(NTile(2).OrderByWindow("Views"), "tile"),
		As(FirstValue(F("Views")).OrderByWindow("Views"), "first"),
		As(LastValue(F("Views")).OrderByWindow("Views"), "last"),
		As(NthValue(F("Views"), 2).OrderByWindow("Views"), "nth"),
		As(CumeDist().OrderByWindow("Views"), "cume"),
		As(PercentRank().OrderByWindow("Views"), "percent"),
		As(Trunc("Created", "quarter"), "quarter"),
		As(Trunc("Created", "week"), "week"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[int64(row["views"].(float64))] = row
	}
	for views, want := range map[int64]struct {
		tile    int64
		nth     any
		cume    float64
		percent float64
	}{
		5:  {1, nil, 1.0 / 3.0, 0},
		10: {1, int64(10), 2.0 / 3.0, 0.5},
		20: {2, int64(10), 1, 1},
	} {
		row := byViews[views]
		if row["tile"] != want.tile || row["first"] != int64(5) || row["last"] != views {
			t.Errorf("window views=%d = %+v", views, row)
		}
		if row["nth"] != want.nth {
			t.Errorf("nth views=%d = %#v", views, row["nth"])
		}
		if row["cume"] != want.cume || row["percent"] != want.percent {
			t.Errorf("distribution views=%d = %+v", views, row)
		}
	}
	quarter, ok := rows[0]["quarter"].(time.Time)
	if !ok || quarter.Month() != time.January || quarter.Day() != 1 {
		t.Fatalf("quarter = %#v", rows[0]["quarter"])
	}
	week, ok := rows[0]["week"].(time.Time)
	if !ok || week.Weekday() != time.Monday || week.Day() != 5 {
		t.Fatalf("week = %#v", rows[0]["week"])
	}
}

func TestStatisticalAggregatesSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("STDDEV_POP", F("Views")), "stddev_pop"),
		As(Func("VAR_POP", F("Views")), "var_pop"),
		As(Func("STDDEV_SAMP", F("Views")), "stddev_samp"),
		As(Func("VARIANCE", F("Views")), "variance"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if math.Abs(row["var_pop"].(float64)-38.88888888888889) > 1e-9 {
		t.Errorf("var_pop = %v", row["var_pop"])
	}
	if math.Abs(row["stddev_pop"].(float64)-6.236095644623235) > 1e-9 {
		t.Errorf("stddev_pop = %v", row["stddev_pop"])
	}
	if math.Abs(row["variance"].(float64)-58.333333333333336) > 1e-9 {
		t.Errorf("variance = %v", row["variance"])
	}
	if math.Abs(row["stddev_samp"].(float64)-7.637626158259733) > 1e-9 {
		t.Errorf("stddev_samp = %v", row["stddev_samp"])
	}
}

func TestWindowStatisticsAndLagDefaultSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(WindowFunc("STDDEV_POP", F("Views")).PartitionBy("Author"), "author_stddev"),
		As(WindowFunc("LAG", F("Views"), 1, 0).OrderByWindow("Views"), "previous"),
	)
	if err != nil {
		t.Fatal(err)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[int64(row["views"].(float64))] = row
	}
	if byViews[5]["author_stddev"] != float64(7.5) || byViews[20]["author_stddev"] != float64(7.5) {
		t.Fatalf("author stddev = %v / %v", byViews[5]["author_stddev"], byViews[20]["author_stddev"])
	}
	if byViews[10]["author_stddev"] != float64(0) {
		t.Fatalf("single stddev = %v", byViews[10]["author_stddev"])
	}
	if byViews[5]["previous"] != int64(0) || byViews[10]["previous"] != int64(5) || byViews[20]["previous"] != int64(10) {
		t.Fatalf("lag defaults = %#v (%T) / %#v (%T) / %#v (%T)", byViews[5]["previous"], byViews[5]["previous"], byViews[10]["previous"], byViews[10]["previous"], byViews[20]["previous"], byViews[20]["previous"])
	}
}

func TestExtractDatePartsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("ID").AnnotateExpressions(ctx,
		As(Extract("Created", "epoch"), "epoch"),
		As(Extract("Created", "millisecond"), "millisecond"),
		As(Extract("Created", "microsecond"), "microsecond"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	first := rows[0]
	created := time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)
	if first["epoch"] != float64(created.Unix()) {
		t.Errorf("epoch = %v", first["epoch"])
	}
	if first["millisecond"] != int64(0) || first["microsecond"] != int64(0) {
		t.Errorf("subsecond = %v / %v", first["millisecond"], first["microsecond"])
	}
}

func TestAdditionalScalarFunctionsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("ID").AnnotateExpressions(ctx,
		As(Func("LEFT", F("Title"), 1), "left"),
		As(Func("RIGHT", F("Title"), 1), "right"),
		As(Func("REPEAT", "x", 3), "repeat"),
		As(Func("STRPOS", F("Title"), "1"), "pos"),
		As(Func("CONCAT_WS", "-", F("Title"), "z"), "ws"),
		As(Func("SPLIT_PART", "a1-b2", "-", 2), "split"),
		As(Func("TRANSLATE", "abc", "abc", "xyz"), "translate"),
		As(Func("ASCII", "A"), "ascii"),
		As(Func("CHR", 65), "chr"),
		As(Func("MD5", "abc"), "md5"),
		As(Func("DATE_PART", "year", F("Created")), "year"),
		As(Func("DATE_TRUNC", "quarter", F("Created")), "quarter"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row["left"] != "a" || row["right"] != "1" || row["repeat"] != "xxx" {
		t.Fatalf("string functions = %+v", row)
	}
	if row["pos"] != int64(2) || row["ws"] != "a1-z" || row["split"] != "b2" {
		t.Fatalf("search functions = %+v", row)
	}
	if row["translate"] != "xyz" || row["ascii"] != int64(65) || row["chr"] != "A" {
		t.Fatalf("character functions = %+v", row)
	}
	if row["md5"] != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("md5 = %v", row["md5"])
	}
	if row["year"] != int64(2026) {
		t.Fatalf("year = %v", row["year"])
	}
	quarter, ok := row["quarter"].(time.Time)
	if !ok || quarter.Month() != time.January || quarter.Day() != 1 {
		t.Fatalf("quarter = %#v", row["quarter"])
	}
}

func TestWindowFramesSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "rolling"),
		As(FirstValue(F("Views")).OrderByWindow("Views").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "first"),
		As(LastValue(F("Views")).OrderByWindow("Views").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "last"),
		As(NthValue(F("Views"), 2).OrderByWindow("Views").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "nth"),
	)
	if err != nil {
		t.Fatal(err)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[int64(row["views"].(float64))] = row
	}
	wantRolling := map[int64]float64{5: 5, 10: 15, 20: 30}
	wantFirst := map[int64]int64{5: 5, 10: 5, 20: 10}
	wantNth := map[int64]any{5: nil, 10: int64(10), 20: int64(20)}
	for views, want := range wantRolling {
		row := byViews[views]
		if row["rolling"] != want || row["first"] != wantFirst[views] || row["last"] != views {
			t.Errorf("frame views=%d = %+v", views, row)
		}
		if row["nth"] != wantNth[views] {
			t.Errorf("nth views=%d = %#v", views, row["nth"])
		}
	}
}

func TestBooleanBitAggregatesAndDatePartsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("BOOL_AND", 1), "all_true"),
		As(Func("BOOL_OR", 0), "all_false"),
		As(Func("BIT_AND", F("Views")), "bit_and"),
		As(Func("BIT_OR", F("Views")), "bit_or"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row["all_true"] != true || row["all_false"] != false {
		t.Fatalf("boolean aggregates = %+v", row)
	}
	if row["bit_and"] != int64(0) || row["bit_or"] != int64(31) {
		t.Fatalf("bit aggregates = %+v", row)
	}
	dateRows, err := Objects[exprPost]().OrderBy("ID").AnnotateExpressions(ctx,
		As(Extract("Created", "timezone"), "timezone"),
		As(Extract("Created", "decade"), "decade"),
		As(Extract("Created", "century"), "century"),
		As(Extract("Created", "millennium"), "millennium"),
		As(Trunc("Created", "decade"), "decade_start"),
		As(Trunc("Created", "century"), "century_start"),
		As(Trunc("Created", "millennium"), "millennium_start"),
	)
	if err != nil {
		t.Fatal(err)
	}
	dateRow := dateRows[0]
	if dateRow["timezone"] != int64(0) || dateRow["decade"] != int64(202) || dateRow["century"] != int64(21) || dateRow["millennium"] != int64(3) {
		t.Fatalf("date parts = %+v", dateRow)
	}
	for key, want := range map[string]time.Time{
		"decade_start":     time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		"century_start":    time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		"millennium_start": time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		got, ok := dateRow[key].(time.Time)
		if !ok || !got.Equal(want) {
			t.Errorf("%s = %#v", key, dateRow[key])
		}
	}
}

func TestBooleanBitWindowSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(WindowFunc("BOOL_AND", 1), "all_true"),
		As(WindowFunc("BIT_OR", F("Views")), "bit_or"),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row["all_true"] != true || row["bit_or"] != int64(31) {
			t.Fatalf("window row = %+v", row)
		}
	}
}

func TestDateArithmeticSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("ID").AnnotateExpressions(ctx,
		As(DateAdd("Created", 1, "month"), "next_month"),
		As(DateSub("Created", 2, "day"), "two_days_before"),
		As(DateAdd("Created", 2, "week"), "two_weeks"),
		As(DateAdd("Created", 3, "hour"), "three_hours"),
	)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	for key, want := range map[string]time.Time{
		"next_month":      time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC),
		"two_days_before": time.Date(2026, 1, 8, 10, 0, 0, 0, time.UTC),
		"two_weeks":       time.Date(2026, 1, 24, 10, 0, 0, 0, time.UTC),
		"three_hours":     time.Date(2026, 1, 10, 13, 0, 0, 0, time.UTC),
	} {
		got, ok := row[key].(time.Time)
		if !ok || !got.Equal(want) {
			t.Errorf("%s = %#v, want %v", key, row[key], want)
		}
	}
}

func TestWindowExcludeAndGroupsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(Cast(F("Author"), "INTEGER"), "author"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE CURRENT ROW"), "without_current"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Author").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE GROUP"), "without_group"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Author").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE TIES"), "without_ties"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Author").WithFrame("GROUPS BETWEEN CURRENT ROW AND CURRENT ROW"), "peer_sum"),
	)
	if err != nil {
		t.Fatal(err)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[int64(row["views"].(float64))] = row
	}
	if byViews[5]["without_current"] != float64(30) || byViews[10]["without_current"] != float64(25) || byViews[20]["without_current"] != float64(15) {
		t.Fatalf("exclude current = %v / %v / %v", byViews[5]["without_current"], byViews[10]["without_current"], byViews[20]["without_current"])
	}
	if byViews[5]["without_group"] != float64(10) || byViews[20]["without_group"] != float64(10) {
		t.Fatalf("exclude group = %v / %v", byViews[5]["without_group"], byViews[20]["without_group"])
	}
	if byViews[5]["without_ties"] != float64(15) || byViews[20]["without_ties"] != float64(30) {
		t.Fatalf("exclude ties = %v / %v", byViews[5]["without_ties"], byViews[20]["without_ties"])
	}
	if byViews[5]["peer_sum"] != float64(25) || byViews[20]["peer_sum"] != float64(25) || byViews[10]["peer_sum"] != float64(10) {
		t.Fatalf("groups = %v / %v / %v", byViews[5]["peer_sum"], byViews[10]["peer_sum"], byViews[20]["peer_sum"])
	}
}

func TestRangeFrameOffsetsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Func("ABS", F("Views")), "views"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").WithFrame("RANGE BETWEEN 1 PRECEDING AND 1 FOLLOWING"), "near"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").WithFrame("RANGE BETWEEN 5 PRECEDING AND CURRENT ROW"), "previous_five"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").WithFrame("RANGE BETWEEN CURRENT ROW AND 5 FOLLOWING"), "next_five"),
	)
	if err != nil {
		t.Fatal(err)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[int64(row["views"].(float64))] = row
	}
	wantNear := map[int64]float64{5: 5, 10: 10, 20: 20}
	wantPrevious := map[int64]float64{5: 5, 10: 15, 20: 20}
	wantNext := map[int64]float64{5: 15, 10: 10, 20: 20}
	for views, row := range byViews {
		if row["near"] != wantNear[views] || row["previous_five"] != wantPrevious[views] || row["next_five"] != wantNext[views] {
			t.Errorf("views=%d row = %+v", views, row)
		}
	}
}

func TestPercentileAggregatesSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(PercentileCont(0.5, "Views"), "cont_median"),
		As(PercentileCont(0.25, "Views"), "cont_quarter"),
		As(PercentileDisc(0.5, "Views"), "disc_median"),
		As(PercentileDisc(0.25, "Views"), "disc_quarter"),
	)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if row["cont_median"] != float64(10) || row["cont_quarter"] != float64(7.5) {
		t.Fatalf("continuous percentiles = %+v", row)
	}
	if row["disc_median"] != float64(10) || row["disc_quarter"] != float64(5) {
		t.Fatalf("discrete percentiles = %+v", row)
	}
}

func TestGroupingSetsRollupCubeSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rollup, err := Objects[exprPost]().GroupByRollup("Author").Annotate(ctx, CountAgg("ID").As("posts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rollup) != 3 {
		t.Fatalf("rollup = %+v", rollup)
	}
	foundTotal := false
	for _, row := range rollup {
		if row["author_id"] == nil && row["posts"] == int64(3) {
			foundTotal = true
		}
	}
	if !foundTotal {
		t.Fatalf("rollup total row missing: %+v", rollup)
	}

	cube, err := Objects[exprPost]().GroupByCube("Author", "Views").Annotate(ctx, CountAgg("ID").As("posts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cube) != 9 {
		t.Fatalf("cube rows = %d: %+v", len(cube), cube)
	}
	foundGrandTotal := false
	for _, row := range cube {
		if row["author_id"] == nil && row["views"] == nil && row["posts"] == int64(3) {
			foundGrandTotal = true
		}
	}
	if !foundGrandTotal {
		t.Fatalf("cube grand total missing: %+v", cube)
	}

	sets, err := Objects[exprPost]().GroupByGroupingSets([]string{"Author"}, nil).Annotate(ctx, CountAgg("ID").As("posts"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 3 {
		t.Fatalf("explicit sets = %+v", sets)
	}
}

func TestAggregateFilterSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	row, err := Objects[exprPost]().Aggregate(ctx,
		CountAgg("ID").Where(Q("Views__gte", 10)).As("popular"),
		Sum("Views").Where(Q("Views__lt", 20)).As("small"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if row["popular"] != int64(2) || row["small"] != int64(15) {
		t.Fatalf("filtered aggregate = %+v", row)
	}
	grouped, err := Objects[exprPost]().GroupBy("Author").Annotate(ctx,
		CountAgg("ID").Where(Q("Views__gte", 10)).As("popular"),
	)
	if err != nil {
		t.Fatal(err)
	}
	total := int64(0)
	for _, group := range grouped {
		total += group["popular"].(int64)
	}
	if total != 2 {
		t.Fatalf("grouped filtered total = %d", total)
	}
}

func TestWindowFilterAndModeSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Cast(F("Views"), "INTEGER"), "views"),
		As(WindowFunc("SUM", F("Views")).OrderByWindow("Views").Where(Q("Views__gte", 10)), "filtered_sum"),
	)
	if err != nil {
		t.Fatal(err)
	}
	byViews := make(map[int64]map[string]any)
	for _, row := range rows {
		byViews[row["views"].(int64)] = row
	}
	if byViews[5]["filtered_sum"] != nil || byViews[10]["filtered_sum"] != float64(10) || byViews[20]["filtered_sum"] != float64(30) {
		t.Fatalf("filtered window = %v / %v / %v", byViews[5]["filtered_sum"], byViews[10]["filtered_sum"], byViews[20]["filtered_sum"])
	}
	row, err := Objects[exprPost]().Aggregate(ctx, Agg{Func: "MODE", Field: "Views"}.As("mode"))
	if err != nil {
		t.Fatal(err)
	}
	if row["mode"] != int64(5) && row["mode"] != float64(5) {
		t.Fatalf("mode = %v", row["mode"])
	}
}

func TestMathFunctionsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().OrderBy("ID").AnnotateExpressions(ctx,
		As(Func("SQRT", 9), "sqrt"),
		As(Func("SIGN", -5), "sign"),
		As(Func("PI"), "pi"),
		As(Func("TRUNC", 3.14159, 2), "trunc"),
		As(Func("LOG", 100), "log"),
		As(Func("LN", Func("EXP", 1)), "ln"),
		As(Func("ATAN2", 1, 1), "atan2"),
		As(Func("DEGREES", Func("RADIANS", 180)), "degrees"),
	)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if row["sqrt"] != float64(3) || row["sign"] != float64(-1) {
		t.Fatalf("basic math = %+v", row)
	}
	if math.Abs(row["pi"].(float64)-math.Pi) > 1e-12 {
		t.Fatalf("pi = %v", row["pi"])
	}
	if math.Abs(row["trunc"].(float64)-3.14) > 1e-12 || math.Abs(row["log"].(float64)-2) > 1e-12 {
		t.Fatalf("log/trunc = %+v", row)
	}
	if math.Abs(row["ln"].(float64)-1) > 1e-12 || math.Abs(row["atan2"].(float64)-math.Pi/4) > 1e-12 {
		t.Fatalf("log/atan = %+v", row)
	}
	if math.Abs(row["degrees"].(float64)-180) > 1e-9 {
		t.Fatalf("degrees = %v", row["degrees"])
	}
}
