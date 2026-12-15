package postgres

import (
	"strings"
	"testing"
	"time"
)

func TestHStoreCodecBranches(t *testing.T) {
	if text, err := (HStore{}).MarshalText(); err != nil || len(text) != 0 {
		t.Fatalf("empty hstore = %q, %v", text, err)
	}
	original := HStore{"z": `last "quoted"`, "a": `first\slash`}
	text, err := original.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != `"a"=>"first\\slash", "z"=>"last \"quoted\""` {
		t.Fatalf("hstore text = %s", text)
	}

	var nilStore *HStore
	if err := nilStore.SetDatabaseValue(""); err == nil || !strings.Contains(err.Error(), "nil HStore") {
		t.Fatalf("nil destination error = %v", err)
	}
	var store HStore
	if err := store.SetDatabaseValue(nil); err != nil || store != nil {
		t.Fatalf("nil source = %#v, %v", store, err)
	}
	if err := store.SetDatabaseValue(map[string]string{"k": "v"}); err != nil || store["k"] != "v" {
		t.Fatalf("map source = %#v, %v", store, err)
	}
	value := "present"
	if err := store.SetDatabaseValue(map[string]*string{"k": &value, "missing": nil}); err != nil {
		t.Fatal(err)
	}
	if len(store) != 1 || store["k"] != "present" {
		t.Fatalf("pointer map = %#v", store)
	}
	if err := store.SetDatabaseValue([]byte(`"a"=>"1", "b"=>"2"`)); err != nil || store["b"] != "2" {
		t.Fatalf("bytes source = %#v, %v", store, err)
	}
	if err := store.SetDatabaseValue(`"empty"=>""`); err != nil || store["empty"] != "" {
		t.Fatalf("empty value = %#v, %v", store, err)
	}
	if err := store.SetDatabaseValue(123); err == nil || !strings.Contains(err.Error(), "cannot scan") {
		t.Fatalf("bad source error = %v", err)
	}
	for _, bad := range []string{`"a"`, `"a"=>`, `"a"=>"b`, `"a"=>"b\`, `"a"=>b`, `"a"=>"b" junk`} {
		if err := store.SetDatabaseValue(bad); err == nil {
			t.Errorf("malformed hstore %q accepted", bad)
		}
	}
}

func TestIntRangeCodecBranches(t *testing.T) {
	if text, err := (IntRange{Empty: true}).MarshalText(); err != nil || string(text) != "empty" {
		t.Fatalf("empty range = %q, %v", text, err)
	}
	if text, err := (IntRange{Lower: -3, Upper: 4, LowerInc: true, UpperInc: true}).MarshalText(); err != nil || string(text) != "[-3,4]" {
		t.Fatalf("inclusive range = %q, %v", text, err)
	}
	if text, err := (IntRange{}).MarshalText(); err != nil || string(text) != "(0,0)" {
		t.Fatalf("exclusive range = %q, %v", text, err)
	}

	var nilRange *IntRange
	if err := nilRange.SetDatabaseValue("empty"); err == nil || !strings.Contains(err.Error(), "nil range") {
		t.Fatalf("nil destination error = %v", err)
	}
	var parsed IntRange
	if err := parsed.SetDatabaseValue(nil); err != nil || !parsed.Empty {
		t.Fatalf("nil source = %+v, %v", parsed, err)
	}
	if err := parsed.SetDatabaseValue("[ 1 , 5 )"); err != nil || parsed.Lower != 1 || parsed.Upper != 5 || !parsed.LowerInc || parsed.UpperInc {
		t.Fatalf("parsed string = %+v, %v", parsed, err)
	}
	if err := parsed.SetDatabaseValue([]byte("(,10]")); err != nil || parsed.Lower != 0 || parsed.Upper != 10 || parsed.LowerInc || !parsed.UpperInc {
		t.Fatalf("parsed bytes = %+v, %v", parsed, err)
	}
	if err := parsed.SetDatabaseValue(42); err == nil || !strings.Contains(err.Error(), "cannot scan") {
		t.Fatalf("bad source error = %v", err)
	}
	for _, bad := range []string{"", "(", "x1,5y", "[1,x)", "[1,2,3)", "1,2"} {
		if err := parsed.SetDatabaseValue(bad); err == nil {
			t.Errorf("malformed int range %q accepted", bad)
		}
	}
}

func TestDateTimeRangeCodecBranches(t *testing.T) {
	if text, err := (DateTimeRange{Empty: true}).MarshalText(); err != nil || string(text) != "empty" {
		t.Fatalf("empty date range = %q, %v", text, err)
	}
	lower := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("X", 3600))
	upper := time.Date(2026, 1, 2, 5, 0, 0, 0, time.UTC)
	text, err := (DateTimeRange{Lower: lower, Upper: upper, LowerInc: true}).MarshalText()
	if err != nil || !strings.HasPrefix(string(text), "[2026-01-02 02:04:05Z,") {
		t.Fatalf("date range marshal = %q, %v", text, err)
	}

	var nilRange *DateTimeRange
	if err := nilRange.SetDatabaseValue("empty"); err == nil || !strings.Contains(err.Error(), "nil range") {
		t.Fatalf("nil destination error = %v", err)
	}
	var parsed DateTimeRange
	if err := parsed.SetDatabaseValue(nil); err != nil || !parsed.Empty {
		t.Fatalf("nil source = %+v, %v", parsed, err)
	}
	if err := parsed.SetDatabaseValue(string(text)); err != nil {
		t.Fatal(err)
	}
	if parsed.Lower.Year() != 2026 || parsed.Lower.Hour() != 2 || !parsed.LowerInc || parsed.UpperInc {
		t.Fatalf("parsed text = %+v", parsed)
	}
	if err := parsed.SetDatabaseValue([]byte(`["2026-01-01 00:00:00+00","2026-02-01 00:00:00+00"]`)); err != nil {
		t.Fatal(err)
	}
	if parsed.Lower.Month() != time.January || parsed.Upper.Month() != time.February || !parsed.UpperInc {
		t.Fatalf("quoted range = %+v", parsed)
	}
	if err := parsed.SetDatabaseValue(42); err == nil || !strings.Contains(err.Error(), "cannot scan") {
		t.Fatalf("bad source error = %v", err)
	}
	for _, bad := range []string{"", "(", "x2026,y", "[2026-01-01, bad]", "[2026-01-01]"} {
		if err := parsed.SetDatabaseValue(bad); err == nil {
			t.Errorf("malformed timestamp range %q accepted", bad)
		}
	}
}
