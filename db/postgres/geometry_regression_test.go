package postgres

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestDeepGeometryIsRejected(t *testing.T) {
	// Each repetition is the header of a collection holding one collection.
	const level = "010700000001000000"
	if _, err := ParseWKT(strings.Repeat(level, 1<<20)); !errors.Is(err, errGeometryTooDeep) {
		t.Errorf("EWKB: %.100v", err)
	}
	deepWKT := strings.Repeat("GEOMETRYCOLLECTION(", 100000) + "POINT(1 2)" + strings.Repeat(")", 100000)
	if _, err := ParseWKT(deepWKT); !errors.Is(err, errGeometryTooDeep) {
		t.Errorf("WKT: %.100v", err)
	}
	nested := Geometry{Kind: "Point", Points: [][]Point{{{X: 1, Y: 2}}}}
	for range maxGeometryDepth + 1 {
		nested = Geometry{Kind: "GeometryCollection", Parts: []Geometry{nested}}
	}
	blob, err := SpatiaLiteEncode(nested)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SpatiaLiteDecode(blob); !errors.Is(err, errGeometryTooDeep) {
		t.Errorf("SpatiaLite: %v", err)
	}
	data, _ := hex.DecodeString(strings.Repeat(level, 3) + "0101000000" + strings.Repeat("00", 16))
	if _, _, err := parseGeometryAt(data, 0); err != nil {
		t.Errorf("shallow collection: %v", err)
	}
}

func TestWKTRoundTrip(t *testing.T) {
	for _, text := range []string{
		"POINT(1 2 3)",
		"POINTM(1 2 3)",
		"POINT(1 2 3 4)",
		"LINESTRING(0 0 1, 1 1 2)",
		"MULTIPOINT((1 2), (3 4))",
		"MULTIPOINT((1 2), EMPTY)",
		"MULTILINESTRING((0 0, 1 1), (2 2, 3 3))",
		"MULTIPOLYGON(((0 0, 0 1, 1 1, 0 0)), ((2 2, 2 3, 3 3, 2 2)))",
		"GEOMETRYCOLLECTION(POINT(1 2), MULTIPOINT((3 4)))",
	} {
		geometry, err := ParseWKT(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if got := geometry.WKT(); got != text {
			t.Errorf("round trip %s = %s", text, got)
		}
	}
	for input, want := range map[string]string{
		"POINT Z (1 2 3)":      "POINT(1 2 3)",
		"MULTIPOINT(1 2, 3 4)": "MULTIPOINT((1 2), (3 4))",
		"point zm (1 2 3 4)":   "POINT(1 2 3 4)",
		"LINESTRING Z EMPTY":   "LINESTRING EMPTY",
	} {
		geometry, err := ParseWKT(input)
		if err != nil || geometry.WKT() != want {
			t.Errorf("%s = %q, %v", input, geometry.WKT(), err)
		}
	}
	for _, bad := range []string{"LINESTRING(0 0, 1 1 1)", "POINT Z (1 2)", "MULTIPOINT((1 2)", "POINTX(1 2)"} {
		if _, err := ParseWKT(bad); err == nil {
			t.Errorf("ParseWKT(%q) succeeded", bad)
		}
	}
	// MySQL only takes two dimensions.
	geometry, err := ParseWKT("POINT(1 2 3)")
	if err != nil || !geometry.HasZ {
		t.Fatalf("HasZ: %+v, %v", geometry, err)
	}
	if wkt, _ := geometry.SQLGeometry(); wkt != "POINT(1 2)" {
		t.Errorf("SQLGeometry = %s", wkt)
	}
}
