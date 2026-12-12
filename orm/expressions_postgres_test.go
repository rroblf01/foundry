package orm

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"
)

func TestExpressionsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "expr-alice", "expr-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(30)
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "expr-bob", "expr-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}

	subquery := Subquery[itUser]{
		Query: Objects[itUser]().Filter("Name", OuterRef{Column: "name"}),
		Field: "Age",
	}
	rows, err := Objects[itUser]().AnnotateExpressions(ctx,
		As(Case(When(Q("Active", true), "active")).Otherwise("inactive"), "band"),
		As(Cast(F("Age"), "TEXT"), "age_text"),
		As(Coalesce(F("Age"), 0), "age"),
		As(Func("UPPER", F("Name")), "upper"),
		As(subquery, "same_age"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, row := range rows {
		if row["band"] != "active" {
			t.Fatalf("band = %+v", row)
		}
		if row["age_text"] == "" || row["upper"] == "" {
			t.Fatalf("row = %+v", row)
		}
	}
}

func TestWindowAndTruncPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	if _, err := CreateUser(ctx, "win-alice", "win-alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateUser(ctx, "win-bob", "win-bob@example.com"); err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().AnnotateExpressions(ctx,
		As(Func("LOWER", F("Name")), "name"),
		As(RowNumber().PartitionBy("Active").OrderByWindow("Name"), "rn"),
		As(WindowFunc("COUNT", F("ID")).PartitionBy("Active"), "total"),
		As(Trunc("Created", "month"), "month"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	byName := make(map[string]map[string]any)
	for _, row := range rows {
		byName[row["name"].(string)] = row
	}
	if byName["win-alice"]["rn"] != int64(1) || byName["win-bob"]["rn"] != int64(2) {
		t.Fatalf("row numbers = %+v", byName)
	}
	if byName["win-alice"]["total"] != int64(2) {
		t.Fatalf("total = %+v", byName["win-alice"])
	}
	month, ok := byName["win-alice"]["month"].(time.Time)
	if !ok || month.Day() != 1 {
		t.Fatalf("trunc = %#v", byName["win-alice"]["month"])
	}
}

func TestRegexAndDateLookupsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "regex-alice", "regex-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "regex-bob", "regex-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", alice.ID).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", bob.ID).Update(ctx, "Created", time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if count, err := Objects[itUser]().Filter("Name__regex", "^regex-(alice|bob)$").Count(ctx); err != nil || count != 2 {
		t.Fatalf("regex = %d, %v", count, err)
	}
	if count, err := Objects[itUser]().Filter("Name__iregex", "^REGEX-ALICE$").Count(ctx); err != nil || count != 1 {
		t.Fatalf("iregex = %d, %v", count, err)
	}
	cases := []struct {
		lookup string
		value  any
		want   int64
	}{
		{"Created__month", 1, 1},
		{"Created__quarter", 1, 2},
		{"Created__iso_year", 2026, 2},
		{"Created__day_of_year", 10, 1},
		{"Created__iso_week", 2, 1},
		{"Created__date", time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC), 1},
	}
	for _, test := range cases {
		count, err := Objects[itUser]().Filter(test.lookup, test.value).Count(ctx)
		if err != nil || count != test.want {
			t.Errorf("%s = %d, %v; want %d", test.lookup, count, err, test.want)
		}
	}
}

func TestAdditionalFunctionsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "func-alice", "func-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(30)
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "func-bob", "func-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", alice.ID).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", bob.ID).Update(ctx, "Created", time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID}).OrderBy("Name").AnnotateExpressions(ctx,
		As(Func("SUBSTR", F("Name"), 1, 5), "sub"),
		As(Func("REPLACE", F("Name"), "func-", ""), "replaced"),
		As(Func("CONCAT", F("Name"), Cast("!", "TEXT")), "concat"),
		As(Func("POWER", Cast(F("Age"), "DOUBLE PRECISION"), Cast(2, "DOUBLE PRECISION")), "power"),
		As(Func("GREATEST", F("Age"), Cast(25, "INTEGER")), "greatest"),
		As(NTile(2).OrderByWindow("Name"), "tile"),
		As(FirstValue(F("Name")).OrderByWindow("Name"), "first"),
		As(LastValue(F("Name")).OrderByWindow("Name"), "last"),
		As(NthValue(F("Name"), 2).OrderByWindow("Name"), "nth"),
		As(CumeDist().OrderByWindow("Name"), "cume"),
		As(PercentRank().OrderByWindow("Name"), "percent"),
		As(Trunc("Created", "quarter"), "quarter"),
		As(Trunc("Created", "week"), "week"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0]["sub"] != "func-" || rows[0]["replaced"] != "alice" || rows[0]["concat"] != "func-alice!" {
		t.Fatalf("strings = %+v", rows[0])
	}
	if fmt.Sprint(rows[0]["power"]) != "900" || fmt.Sprint(rows[1]["power"]) != "400" {
		t.Fatalf("power = %v / %v", rows[0]["power"], rows[1]["power"])
	}
	if fmt.Sprint(rows[0]["greatest"]) != "30" || fmt.Sprint(rows[1]["greatest"]) != "25" {
		t.Fatalf("greatest = %v / %v", rows[0]["greatest"], rows[1]["greatest"])
	}
	if rows[0]["tile"] != int64(1) || rows[1]["tile"] != int64(2) {
		t.Fatalf("tiles = %v / %v", rows[0]["tile"], rows[1]["tile"])
	}
	if rows[0]["first"] != "func-alice" || rows[0]["last"] != "func-alice" || rows[1]["last"] != "func-bob" {
		t.Fatalf("values = %+v / %+v", rows[0], rows[1])
	}
	if rows[0]["nth"] != nil || rows[1]["nth"] != "func-bob" {
		t.Fatalf("nth = %v / %v", rows[0]["nth"], rows[1]["nth"])
	}
	if fmt.Sprint(rows[0]["cume"]) != "0.5" || fmt.Sprint(rows[1]["cume"]) != "1" {
		t.Fatalf("cume = %v / %v", rows[0]["cume"], rows[1]["cume"])
	}
	if fmt.Sprint(rows[0]["percent"]) != "0" || fmt.Sprint(rows[1]["percent"]) != "1" {
		t.Fatalf("percent = %v / %v", rows[0]["percent"], rows[1]["percent"])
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

func numberValue(t *testing.T, value any) float64 {
	t.Helper()
	number, err := strconv.ParseFloat(fmt.Sprint(value), 64)
	if err != nil {
		t.Fatalf("number %#v: %v", value, err)
	}
	return number
}

func TestStatisticalAndExtractPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "stat-alice", "stat-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(30)
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "stat-bob", "stat-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", alice.ID).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", bob.ID).Update(ctx, "Created", time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID}).AnnotateExpressions(ctx,
		As(Func("STDDEV_POP", F("Age")), "stddev_pop"),
		As(Func("VAR_POP", F("Age")), "var_pop"),
		As(Func("STDDEV_SAMP", F("Age")), "stddev_samp"),
		As(Func("VARIANCE", F("Age")), "variance"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("aggregate rows = %+v", rows)
	}
	if numberValue(t, rows[0]["stddev_pop"]) != 5 || numberValue(t, rows[0]["var_pop"]) != 25 {
		t.Fatalf("population stats = %+v", rows[0])
	}
	if numberValue(t, rows[0]["variance"]) != 50 {
		t.Fatalf("variance = %+v", rows[0])
	}
	sample := numberValue(t, rows[0]["stddev_samp"])
	if sample < 7.07 || sample > 7.08 {
		t.Fatalf("stddev_samp = %v", rows[0]["stddev_samp"])
	}

	rows, err = Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID}).OrderBy("Name").AnnotateExpressions(ctx,
		As(Cast(F("Age"), "INTEGER"), "age"),
		As(WindowFunc("STDDEV_POP", F("Age")), "stddev"),
		As(WindowFunc("LAG", F("Age"), 1, 0).OrderByWindow("Name"), "previous"),
		As(Extract("Created", "epoch"), "epoch"),
		As(Extract("Created", "millisecond"), "millisecond"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("window rows = %+v", rows)
	}
	if numberValue(t, rows[0]["stddev"]) != 5 || numberValue(t, rows[1]["stddev"]) != 5 {
		t.Fatalf("window stddev = %v / %v", rows[0]["stddev"], rows[1]["stddev"])
	}
	if numberValue(t, rows[0]["previous"]) != 0 || numberValue(t, rows[1]["previous"]) != 30 {
		t.Fatalf("lag defaults = %v / %v", rows[0]["previous"], rows[1]["previous"])
	}
	if numberValue(t, rows[0]["epoch"]) != float64(time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC).Unix()) {
		t.Fatalf("epoch = %#v", rows[0]["epoch"])
	}
	if numberValue(t, rows[0]["millisecond"]) != 0 {
		t.Fatalf("millisecond = %#v", rows[0]["millisecond"])
	}
}

func TestAdditionalScalarAndFramesPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "frame-alice", "frame-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(10)
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", alice.ID).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "frame-bob", "frame-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}
	carol, err := CreateUser(ctx, "frame-carol", "frame-carol@example.com")
	if err != nil {
		t.Fatal(err)
	}
	carol.Age = ptr(30)
	if err := Save(ctx, carol); err != nil {
		t.Fatal(err)
	}

	rows, err := Objects[itUser]().Filter("ID", alice.ID).AnnotateExpressions(ctx,
		As(Func("LEFT", F("Name"), Cast(5, "INTEGER")), "left"),
		As(Func("RIGHT", F("Name"), Cast(5, "INTEGER")), "right"),
		As(Func("REPEAT", Cast("x", "TEXT"), Cast(3, "INTEGER")), "repeat"),
		As(Func("STRPOS", F("Name"), Cast("-", "TEXT")), "pos"),
		As(Func("CONCAT_WS", Cast("-", "TEXT"), F("Name"), Cast("z", "TEXT")), "ws"),
		As(Func("SPLIT_PART", F("Name"), Cast("-", "TEXT"), Cast(2, "INTEGER")), "split"),
		As(Func("TRANSLATE", Cast("abc", "TEXT"), Cast("abc", "TEXT"), Cast("xyz", "TEXT")), "translate"),
		As(Func("ASCII", Cast("A", "TEXT")), "ascii"),
		As(Func("CHR", Cast(65, "INTEGER")), "chr"),
		As(Func("MD5", Cast("abc", "TEXT")), "md5"),
		As(Func("DATE_PART", Cast("year", "TEXT"), F("Created")), "year"),
		As(Func("DATE_TRUNC", Cast("quarter", "TEXT"), F("Created")), "quarter"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("scalar rows = %+v", rows)
	}
	row := rows[0]
	if row["left"] != "frame" || row["right"] != "alice" || row["repeat"] != "xxx" {
		t.Fatalf("string functions = %+v", row)
	}
	if numberValue(t, row["pos"]) != 6 || row["ws"] != "frame-alice-z" || row["split"] != "alice" {
		t.Fatalf("search functions = %+v", row)
	}
	if row["translate"] != "xyz" || numberValue(t, row["ascii"]) != 65 || row["chr"] != "A" {
		t.Fatalf("character functions = %+v", row)
	}
	if row["md5"] != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("md5 = %v", row["md5"])
	}
	if numberValue(t, row["year"]) != 2026 {
		t.Fatalf("year = %v", row["year"])
	}
	quarter, ok := row["quarter"].(time.Time)
	if !ok || quarter.Month() != time.January || quarter.Day() != 1 {
		t.Fatalf("quarter = %#v", row["quarter"])
	}

	rows, err = Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID, carol.ID}).OrderBy("Name").AnnotateExpressions(ctx,
		As(Cast(F("Age"), "INTEGER"), "age"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Name").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "rolling"),
		As(FirstValue(F("Age")).OrderByWindow("Name").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "first"),
		As(LastValue(F("Age")).OrderByWindow("Name").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "last"),
		As(NthValue(F("Age"), 2).OrderByWindow("Name").WithFrame("ROWS BETWEEN 1 PRECEDING AND CURRENT ROW"), "nth"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("frame rows = %+v", rows)
	}
	wantRolling := []float64{10, 30, 50}
	wantFirst := []float64{10, 10, 20}
	wantNth := []any{nil, float64(20), float64(30)}
	for index, row := range rows {
		if numberValue(t, row["rolling"]) != wantRolling[index] || numberValue(t, row["first"]) != wantFirst[index] {
			t.Errorf("frame row %d = %+v", index, row)
		}
		if numberValue(t, row["last"]) != float64((index+1)*10) {
			t.Errorf("last row %d = %+v", index, row)
		}
		if wantNth[index] == nil {
			if row["nth"] != nil {
				t.Errorf("nth row %d = %#v", index, row["nth"])
			}
		} else if numberValue(t, row["nth"]) != wantNth[index].(float64) {
			t.Errorf("nth row %d = %#v", index, row["nth"])
		}
	}
}

func TestBooleanBitAndDatePartsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "bool-alice", "bool-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(10)
	alice.Active = true
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "bool-bob", "bool-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	bob.Active = false
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}
	carol, err := CreateUser(ctx, "bool-carol", "bool-carol@example.com")
	if err != nil {
		t.Fatal(err)
	}
	carol.Age = ptr(30)
	carol.Active = true
	if err := Save(ctx, carol); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID, carol.ID}).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID, carol.ID}).AnnotateExpressions(ctx,
		As(Func("BOOL_AND", F("Active")), "all_true"),
		As(Func("BOOL_OR", F("Active")), "any_true"),
		As(Func("BIT_AND", F("Age")), "bit_and"),
		As(Func("BIT_OR", F("Age")), "bit_or"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("aggregate rows = %+v", rows)
	}
	if rows[0]["all_true"] != false || rows[0]["any_true"] != true {
		t.Fatalf("boolean aggregates = %+v", rows[0])
	}
	if numberValue(t, rows[0]["bit_and"]) != 0 || numberValue(t, rows[0]["bit_or"]) != 30 {
		t.Fatalf("bit aggregates = %+v", rows[0])
	}
	rows, err = Objects[itUser]().Filter("ID__in", []int64{alice.ID, bob.ID, carol.ID}).AnnotateExpressions(ctx,
		As(WindowFunc("BIT_OR", F("Age")), "window_bit_or"),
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
	for _, row := range rows {
		if numberValue(t, row["window_bit_or"]) != 30 {
			t.Fatalf("window bit_or = %+v", row)
		}
		if numberValue(t, row["timezone"]) != 0 || numberValue(t, row["decade"]) != 202 ||
			numberValue(t, row["century"]) != 21 || numberValue(t, row["millennium"]) != 3 {
			t.Fatalf("date parts = %+v", row)
		}
		for key, want := range map[string]time.Time{
			"decade_start":     time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
			"century_start":    time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
			"millennium_start": time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		} {
			got, ok := row[key].(time.Time)
			if !ok || !got.Equal(want) {
				t.Errorf("%s = %#v", key, row[key])
			}
		}
	}
}

func TestDateArithmeticPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "date-alice", "date-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Filter("ID", alice.ID).Update(ctx, "Created", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().Filter("ID", alice.ID).AnnotateExpressions(ctx,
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

func TestWindowExcludeAndGroupsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"group-a", "group-b", "group-c"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		age := 10
		if index == 2 {
			age = 20
		}
		user.Age = ptr(age)
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[itUser]().Filter("Name__startswith", "group-").OrderBy("Name").AnnotateExpressions(ctx,
		As(Cast(F("Age"), "INTEGER"), "age"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Name").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE CURRENT ROW"), "without_current"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE GROUP"), "without_group"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING EXCLUDE TIES"), "without_ties"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("GROUPS BETWEEN CURRENT ROW AND CURRENT ROW"), "peer_sum"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	wantCurrent := []float64{30, 30, 20}
	wantGroup := []float64{20, 20, 20}
	wantTies := []float64{30, 30, 40}
	wantPeer := []float64{20, 20, 20}
	for index, row := range rows {
		if numberValue(t, row["without_current"]) != wantCurrent[index] ||
			numberValue(t, row["without_group"]) != wantGroup[index] ||
			numberValue(t, row["without_ties"]) != wantTies[index] ||
			numberValue(t, row["peer_sum"]) != wantPeer[index] {
			t.Errorf("row %d = %+v", index, row)
		}
	}
}

func TestRangeFrameOffsetsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"range-a", "range-b", "range-c"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		user.Age = ptr(10 * (index + 1))
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[itUser]().Filter("Name__startswith", "range-").OrderBy("Name").AnnotateExpressions(ctx,
		As(Cast(F("Age"), "INTEGER"), "age"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("RANGE BETWEEN 10 PRECEDING AND CURRENT ROW"), "previous_ten"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("RANGE BETWEEN CURRENT ROW AND 10 FOLLOWING"), "next_ten"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").WithFrame("RANGE BETWEEN 1 PRECEDING AND 1 FOLLOWING"), "near"),
	)
	if err != nil {
		t.Fatal(err)
	}
	wantPrevious := []float64{10, 30, 50}
	wantNext := []float64{30, 50, 30}
	wantNear := []float64{10, 20, 30}
	for index, row := range rows {
		if numberValue(t, row["previous_ten"]) != wantPrevious[index] ||
			numberValue(t, row["next_ten"]) != wantNext[index] ||
			numberValue(t, row["near"]) != wantNear[index] {
			t.Errorf("row %d = %+v", index, row)
		}
	}
}

func TestPercentileAggregatesPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"pct-a", "pct-b", "pct-c"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		user.Age = ptr(10 * (index + 1))
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[itUser]().Filter("Name__startswith", "pct-").AnnotateExpressions(ctx,
		As(PercentileCont(0.5, "Age"), "cont_median"),
		As(PercentileCont(0.25, "Age"), "cont_quarter"),
		As(PercentileDisc(0.5, "Age"), "disc_median"),
		As(PercentileDisc(0.25, "Age"), "disc_quarter"),
	)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if numberValue(t, row["cont_median"]) != 20 || numberValue(t, row["cont_quarter"]) != 15 {
		t.Fatalf("continuous percentiles = %+v", row)
	}
	if numberValue(t, row["disc_median"]) != 20 || numberValue(t, row["disc_quarter"]) != 10 {
		t.Fatalf("discrete percentiles = %+v", row)
	}
}

func TestGroupingSetsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"set-a", "set-b", "set-c", "set-d"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		user.Active = index < 2
		user.Age = ptr(10 + 10*(index%2))
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	rollup, err := Objects[itUser]().Filter("Name__startswith", "set-").GroupByRollup("Active").Annotate(ctx, CountAgg("ID").As("users"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rollup) != 3 {
		t.Fatalf("rollup = %+v", rollup)
	}
	foundTotal := false
	for _, row := range rollup {
		if row["active"] == nil && row["users"] == int64(4) {
			foundTotal = true
		}
	}
	if !foundTotal {
		t.Fatalf("rollup total missing: %+v", rollup)
	}
	cube, err := Objects[itUser]().Filter("Name__startswith", "set-").GroupByCube("Active", "Age").Annotate(ctx, CountAgg("ID").As("users"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cube) != 9 {
		t.Fatalf("cube rows = %d: %+v", len(cube), cube)
	}
	foundGrand := false
	for _, row := range cube {
		if row["active"] == nil && row["age"] == nil && row["users"] == int64(4) {
			foundGrand = true
		}
	}
	if !foundGrand {
		t.Fatalf("cube grand total missing: %+v", cube)
	}
	sets, err := Objects[itUser]().Filter("Name__startswith", "set-").GroupByGroupingSets([]string{"Active"}, nil).Annotate(ctx, CountAgg("ID").As("users"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 3 {
		t.Fatalf("explicit sets = %+v", sets)
	}
}

func TestAggregateFilterPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"filter-a", "filter-b", "filter-c"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		user.Age = ptr(10 * (index + 1))
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	row, err := Objects[itUser]().Filter("Name__startswith", "filter-").Aggregate(ctx,
		CountAgg("ID").Where(Q("Age__gte", 20)).As("adults"),
		Sum("Age").Where(Q("Age__lt", 30)).As("young_sum"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if numberValue(t, row["adults"]) != 2 || numberValue(t, row["young_sum"]) != 30 {
		t.Fatalf("filtered aggregate = %+v", row)
	}
}

func TestWindowFilterAndModePostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for index, name := range []string{"wfilter-a", "wfilter-b", "wfilter-c"} {
		user, err := CreateUser(ctx, name, name+"@example.com")
		if err != nil {
			t.Fatal(err)
		}
		user.Age = ptr(10 * (index + 1))
		if err := Save(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[itUser]().Filter("Name__startswith", "wfilter-").OrderBy("Name").AnnotateExpressions(ctx,
		As(Cast(F("Age"), "INTEGER"), "age"),
		As(WindowFunc("SUM", F("Age")).OrderByWindow("Age").Where(Q("Age__gte", 20)), "filtered_sum"),
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{nil, float64(20), float64(50)}
	for index, row := range rows {
		if want[index] == nil {
			if row["filtered_sum"] != nil {
				t.Errorf("filtered row %d = %+v", index, row)
			}
		} else if numberValue(t, row["filtered_sum"]) != want[index].(float64) {
			t.Errorf("filtered row %d = %+v", index, row)
		}
	}
	mode, err := Objects[itUser]().Filter("Name__startswith", "wfilter-").Aggregate(ctx, Agg{Func: "MODE", Field: "Age"}.As("mode"))
	if err != nil {
		t.Fatal(err)
	}
	if numberValue(t, mode["mode"]) != 10 {
		t.Fatalf("mode = %+v", mode)
	}
}

func TestMathFunctionsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	user, err := CreateUser(ctx, "math-user", "math@example.com")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Objects[itUser]().Filter("ID", user.ID).AnnotateExpressions(ctx,
		As(Func("SQRT", Cast(9, "DOUBLE PRECISION")), "sqrt"),
		As(Func("SIGN", Cast(-5, "DOUBLE PRECISION")), "sign"),
		As(Func("PI"), "pi"),
		As(Func("TRUNC", Cast(3.14159, "NUMERIC"), Cast(2, "INTEGER")), "trunc"),
		As(Func("LOG", Cast(100, "DOUBLE PRECISION")), "log"),
		As(Func("LN", Func("EXP", Cast(1, "DOUBLE PRECISION"))), "ln"),
		As(Func("ATAN2", Cast(1, "DOUBLE PRECISION"), Cast(1, "DOUBLE PRECISION")), "atan2"),
		As(Func("DEGREES", Func("RADIANS", Cast(180, "DOUBLE PRECISION"))), "degrees"),
	)
	if err != nil {
		t.Fatal(err)
	}
	row := rows[0]
	if numberValue(t, row["sqrt"]) != 3 || numberValue(t, row["sign"]) != -1 {
		t.Fatalf("basic math = %+v", row)
	}
	if math.Abs(numberValue(t, row["pi"])-math.Pi) > 1e-12 ||
		math.Abs(numberValue(t, row["trunc"])-3.14) > 1e-12 ||
		math.Abs(numberValue(t, row["log"])-2) > 1e-12 {
		t.Fatalf("pi/log/trunc = %+v", row)
	}
	if math.Abs(numberValue(t, row["ln"])-1) > 1e-12 || math.Abs(numberValue(t, row["atan2"])-math.Pi/4) > 1e-12 {
		t.Fatalf("ln/atan = %+v", row)
	}
	if math.Abs(numberValue(t, row["degrees"])-180) > 1e-9 {
		t.Fatalf("degrees = %+v", row)
	}
}
