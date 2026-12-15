package postgres

import (
	"strings"
	"testing"
)

func TestGeometryWKTAndEWKTFormatting(t *testing.T) {
	point := Geometry{Kind: "Point", SRID: 4326, Points: [][]Point{{{X: 1, Y: 2.5}}}}
	if got := point.WKT(); got != "POINT(1 2.5)" {
		t.Fatalf("point WKT = %q", got)
	}
	if got := point.EWKT(); got != "SRID=4326;POINT(1 2.5)" {
		t.Fatalf("point EWKT = %q", got)
	}
	if got := (Geometry{Kind: "Point", Points: [][]Point{{{X: 1, Y: 2}}}}).EWKT(); got != "POINT(1 2)" {
		t.Fatalf("no-SRID EWKT = %q", got)
	}
	if got := (Geometry{Kind: "Point", SRID: 4326}).EWKT(); got != "SRID=4326;POINT EMPTY" {
		t.Fatalf("empty EWKT = %q", got)
	}
	if got := (Geometry{}).EWKT(); got != "" {
		t.Fatalf("unknown empty EWKT = %q", got)
	}
	emptyCases := map[string]Geometry{
		"POINT EMPTY":              {Kind: "Point"},
		"POINT EMPTY ":             {Kind: "Point", Points: [][]Point{{}}},
		"LINESTRING EMPTY":         {Kind: "LineString"},
		"POLYGON EMPTY":            {Kind: "Polygon"},
		"MULTIPOINT EMPTY":         {Kind: "MultiPoint"},
		"MULTILINESTRING EMPTY":    {Kind: "MultiLineString"},
		"MULTIPOLYGON EMPTY":       {Kind: "MultiPolygon"},
		"GEOMETRYCOLLECTION EMPTY": {Kind: "GeometryCollection"},
	}
	for want, geometry := range emptyCases {
		if got := geometry.WKT(); got != strings.TrimSpace(want) {
			t.Errorf("empty WKT = %q, want %q", got, strings.TrimSpace(want))
		}
	}
	if got := (Geometry{Kind: "Unknown"}).WKT(); got != "" {
		t.Fatalf("unknown kind WKT = %q", got)
	}

	line := Geometry{Kind: "LineString", Points: [][]Point{{{X: 0, Y: 0}, {X: 1, Y: 1}}}}
	if got := line.WKT(); got != "LINESTRING(0 0, 1 1)" {
		t.Fatalf("line WKT = %q", got)
	}
	polygon := Geometry{Kind: "Polygon", Points: [][]Point{
		{{X: 0, Y: 0}, {X: 0, Y: 1}, {X: 1, Y: 1}, {X: 0, Y: 0}},
		{{X: 0.2, Y: 0.2}, {X: 0.2, Y: 0.4}, {X: 0.4, Y: 0.4}, {X: 0.2, Y: 0.2}},
	}}
	if got := polygon.WKT(); got != "POLYGON((0 0, 0 1, 1 1, 0 0), (0.2 0.2, 0.2 0.4, 0.4 0.4, 0.2 0.2))" {
		t.Fatalf("polygon WKT = %q", got)
	}
	collection := Geometry{Kind: "GeometryCollection", Parts: []Geometry{point, line}}
	if got := collection.WKT(); got != "GEOMETRYCOLLECTION(POINT(1 2.5), LINESTRING(0 0, 1 1))" {
		t.Fatalf("collection WKT = %q", got)
	}
	multi := Geometry{Kind: "MultiPoint", Parts: []Geometry{point}}
	if got := multi.WKT(); got != "MULTIPOINT(POINT(1 2.5))" {
		t.Fatalf("multipoint WKT = %q", got)
	}
}

func TestParseWKTAndDatabaseValue(t *testing.T) {
	parsed, err := ParseWKT("SRID=4326;POINT(1 2)")
	if err != nil || parsed.Kind != "Point" || parsed.SRID != 4326 || parsed.Points[0][0].X != 1 || parsed.Points[0][0].Y != 2 {
		t.Fatalf("parse EWKT = %+v, %v", parsed, err)
	}
	if got := parsed.EWKT(); got != "SRID=4326;POINT(1 2)" {
		t.Fatalf("roundtrip EWKT = %q", got)
	}
	parsed, err = ParseWKT("  point(1 2 3)  ")
	if err != nil || parsed.Points[0][0].Z != 3 {
		t.Fatalf("parse Z = %+v, %v", parsed, err)
	}
	parsed, err = ParseWKT("LINESTRING(0 0, 1 1)")
	if err != nil || parsed.Kind != "LineString" || len(parsed.Points[0]) != 2 {
		t.Fatalf("parse line = %+v, %v", parsed, err)
	}
	parsed, err = ParseWKT("POLYGON((0 0, 0 1, 1 1, 0 0), (0.2 0.2, 0.2 0.4, 0.4 0.4, 0.2 0.2))")
	if err != nil || len(parsed.Points) != 2 || len(parsed.Points[1]) != 4 {
		t.Fatalf("parse polygon = %+v, %v", parsed, err)
	}
	parsed, err = ParseWKT("POLYGON((0 0, 0 1, 1 1, 0 0),\n\t(0.2 0.2, 0.2 0.4, 0.4 0.4, 0.2 0.2))")
	if err != nil || len(parsed.Points) != 2 {
		t.Fatalf("parse polygon with whitespace = %+v, %v", parsed, err)
	}
	for _, empty := range []struct {
		text string
		kind string
	}{
		{"POINT EMPTY", "Point"},
		{"LINESTRING EMPTY", "LineString"},
		{"POLYGON EMPTY", "Polygon"},
	} {
		parsed, err := ParseWKT(empty.text)
		if err != nil || parsed.Kind != empty.kind || !parsed.IsEmpty() {
			t.Errorf("parse %q = %+v, %v", empty.text, parsed, err)
		}
	}
	// EWKB hex fallback.
	ewkb := "0101000020E6100000000000000000F03F0000000000000040"
	parsed, err = ParseWKT(ewkb)
	if err != nil || parsed.SRID != 4326 || len(parsed.EWKB) == 0 || parsed.Kind != "Point" {
		t.Fatalf("parse EWKB = %+v, %v", parsed, err)
	}

	for _, bad := range []string{
		"",
		"SRID=4326",
		"SRID=bad;POINT(1 2)",
		"POINT(1)",
		"POINT(1 2, 3 4)",
		"POINT(1 bad)",
		"POINT(1 bad 3)",
		"POINT(bad 2)",
		"POINT(1 2 3 4 bad)",
		"LINESTRING(0 0",
		"LINESTRING 0 0",
		"POLYGON((0 0, 1 1)",
		"POLYGON(0 0)",
		"CIRCLE(0 0, 1)",
		"not-hex-or-wkt",
	} {
		if _, err := ParseWKT(bad); err == nil {
			t.Errorf("ParseWKT(%q) succeeded", bad)
		}
	}

	var nilGeometry *Geometry
	if err := nilGeometry.SetDatabaseValue("POINT(1 2)"); err == nil || !strings.Contains(err.Error(), "nil geometry") {
		t.Fatalf("nil geometry error = %v", err)
	}
	var geometry Geometry
	if err := geometry.SetDatabaseValue(nil); err != nil || geometry.Kind != "" {
		t.Fatalf("nil source = %+v, %v", geometry, err)
	}
	if err := geometry.SetDatabaseValue(parsed); err != nil || geometry.Kind != parsed.Kind {
		t.Fatalf("geometry source = %+v, %v", geometry, err)
	}
	if err := geometry.SetDatabaseValue("POINT(3 4)"); err != nil || geometry.Points[0][0].X != 3 {
		t.Fatalf("string source = %+v, %v", geometry, err)
	}
	if err := geometry.SetDatabaseValue([]byte("POINT(5 6)")); err != nil || geometry.Points[0][0].X != 5 {
		t.Fatalf("bytes source = %+v, %v", geometry, err)
	}
	if err := geometry.SetDatabaseValue("bad"); err == nil {
		t.Fatal("invalid string accepted")
	}
	if err := geometry.SetDatabaseValue([]byte("bad")); err == nil {
		t.Fatal("invalid bytes accepted")
	}
	if err := geometry.SetDatabaseValue(42); err == nil || !strings.Contains(err.Error(), "cannot scan") {
		t.Fatalf("bad source error = %v", err)
	}
}
