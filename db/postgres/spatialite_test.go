package postgres

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestSpatiaLiteBlobCodec(t *testing.T) {
	pointGeom := func(x, y float64) Geometry {
		return Geometry{Kind: "Point", SRID: 4326, Points: [][]Point{{{X: x, Y: y}}}}
	}
	lineGeom := func(points ...Point) Geometry {
		return Geometry{Kind: "LineString", SRID: 4326, Points: [][]Point{points}}
	}
	polyGeom := func(points ...Point) Geometry {
		return Geometry{Kind: "Polygon", SRID: 4326, Points: [][]Point{points}}
	}
	cases := []struct {
		name     string
		wkt      string
		geometry Geometry
		kind     string
		srid     int32
	}{
		{"point", `SRID=4326;POINT(1 2)`, Geometry{}, "Point", 4326},
		{"line", `SRID=3857;LINESTRING(0 0, 1 1, 2 0)`, Geometry{}, "LineString", 3857},
		{"polygon", `SRID=4326;POLYGON((0 0,0 4,4 4,4 0,0 0))`, Geometry{}, "Polygon", 4326},
		{"multipoint", "", Geometry{Kind: "MultiPoint", SRID: 4326, Parts: []Geometry{pointGeom(1, 1), pointGeom(2, 2)}}, "MultiPoint", 4326},
		{"multiline", "", Geometry{Kind: "MultiLineString", SRID: 4326, Parts: []Geometry{
			lineGeom(Point{0, 0, 0, 0}, Point{1, 1, 0, 0}),
			lineGeom(Point{2, 2, 0, 0}, Point{3, 3, 0, 0}),
		}}, "MultiLineString", 4326},
		{"multipolygon", "", Geometry{Kind: "MultiPolygon", SRID: 4326, Parts: []Geometry{
			polyGeom(Point{0, 0, 0, 0}, Point{0, 1, 0, 0}, Point{1, 1, 0, 0}, Point{1, 0, 0, 0}, Point{0, 0, 0, 0}),
		}}, "MultiPolygon", 4326},
		{"collection", "", Geometry{Kind: "GeometryCollection", SRID: 4326, Parts: []Geometry{
			pointGeom(1, 1), lineGeom(Point{0, 0, 0, 0}, Point{2, 2, 0, 0}),
		}}, "GeometryCollection", 4326},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			geometry := testCase.geometry
			if testCase.wkt != "" {
				var err error
				geometry, err = ParseWKT(testCase.wkt)
				if err != nil {
					t.Fatal(err)
				}
			}
			blob, err := SpatiaLiteEncode(geometry)
			if err != nil {
				t.Fatal(err)
			}
			if len(blob) < 44 || blob[0] != 0x00 || blob[1] != 0x01 || blob[38] != 0x7c || blob[len(blob)-1] != 0xfe {
				t.Fatalf("blob markers = %x", blob[:minInt(len(blob), 45)])
			}
			decoded, err := SpatiaLiteDecode(blob)
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Kind != testCase.kind || decoded.SRID != testCase.srid {
				t.Fatalf("decoded kind/srid = %q/%d", decoded.Kind, decoded.SRID)
			}
			if testCase.wkt != "" && !strings.Contains(strings.ToUpper(decoded.WKT()), strings.SplitN(strings.SplitN(testCase.wkt, ";", 2)[1], "(", 2)[0]) {
				t.Fatalf("decoded WKT = %q", decoded.WKT())
			}
			var scanned Geometry
			if err := scanned.SetDatabaseValue(blob); err != nil {
				t.Fatal(err)
			}
			if scanned.Kind != testCase.kind || scanned.SRID != testCase.srid {
				t.Fatalf("scanned = %+v", scanned)
			}
			methodBlob, err := geometry.SpatiaLiteBlob()
			if err != nil || len(methodBlob) != len(blob) {
				t.Fatalf("SpatiaLiteBlob = %d, %v", len(methodBlob), err)
			}
		})
	}
	// Point with Z and M dimensions round-trips through extended classes.
	zm := Geometry{Kind: "Point", SRID: 4326, HasZ: true, HasM: true,
		Points: [][]Point{{{X: 1, Y: 2, Z: 3, M: 4}}}}
	blob, err := SpatiaLiteEncode(zm)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := SpatiaLiteDecode(blob)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.HasZ || !decoded.HasM || len(decoded.Points) != 1 || len(decoded.Points[0]) != 1 {
		t.Fatalf("decoded ZM = %+v", decoded)
	}
	point := decoded.Points[0][0]
	if point.X != 1 || point.Y != 2 || point.Z != 3 || point.M != 4 {
		t.Fatalf("decoded ZM point = %+v", point)
	}
	class := binary.LittleEndian.Uint32(blob[39:43])
	if class != 3001 {
		t.Fatalf("ZM class = %d", class)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestSpatiaLiteBlobErrors(t *testing.T) {
	point, _ := ParseWKT("SRID=4326;POINT(1 2)")
	blob, err := SpatiaLiteEncode(point)
	if err != nil {
		t.Fatal(err)
	}
	// Header encodes the SRID, MBR and 0x7c marker.
	if srid := int32(binary.LittleEndian.Uint32(blob[2:6])); srid != 4326 {
		t.Fatalf("srid = %d", srid)
	}
	minX := math.Float64frombits(binary.LittleEndian.Uint64(blob[6:14]))
	maxX := math.Float64frombits(binary.LittleEndian.Uint64(blob[22:30]))
	if minX != 1 || maxX != 1 {
		t.Fatalf("MBR = %g..%g", minX, maxX)
	}
	if _, err := SpatiaLiteEncode(Geometry{Kind: "Unknown"}); err == nil {
		t.Fatal("unknown geometry kind encoded")
	}
	if _, err := SpatiaLiteEncode(Geometry{Kind: "LineString"}); err == nil {
		t.Fatal("empty LineString encoded")
	}
	if _, err := SpatiaLiteEncode(Geometry{Kind: "MultiPoint", HasZ: true, Parts: []Geometry{{Kind: "LineString"}}}); err == nil {
		t.Fatal("mismatched collection class encoded")
	}
	if _, err := SpatiaLiteDecode([]byte{0, 1}); err == nil {
		t.Fatal("short blob accepted")
	}
	bad := append([]byte{}, blob...)
	bad[0] = 1
	if _, err := SpatiaLiteDecode(bad); err == nil {
		t.Fatal("bad start marker accepted")
	}
	bad = append([]byte{}, blob...)
	bad[1] = 2
	if _, err := SpatiaLiteDecode(bad); err == nil {
		t.Fatal("bad endian marker accepted")
	}
	bad = append([]byte{}, blob...)
	bad[1] = 0x80
	if _, err := SpatiaLiteDecode(bad); err == nil {
		t.Fatal("tiny point marker accepted")
	}
	bad = append([]byte{}, blob...)
	bad[38] = 0
	if _, err := SpatiaLiteDecode(bad); err == nil {
		t.Fatal("bad MBR marker accepted")
	}
	bad = append([]byte{}, blob...)
	bad[len(bad)-1] = 0
	if _, err := SpatiaLiteDecode(bad); err == nil {
		t.Fatal("bad end marker accepted")
	}
	badClass := append([]byte{}, blob...)
	binary.LittleEndian.PutUint32(badClass[39:43], 1000002)
	if _, err := SpatiaLiteDecode(badClass); err == nil {
		t.Fatal("compressed class accepted")
	}
	if _, err := SpatiaLiteDecode(blob[:len(blob)-1]); err == nil {
		t.Fatal("truncated blob accepted")
	}
	if _, err := SpatiaLiteDecode(append(append([]byte{}, blob...), 0)); err == nil {
		t.Fatal("trailing blob bytes accepted")
	}
	badCount := append([]byte{}, blob...)
	// Point body followed by extra bytes before 0xfe is rejected.
	badCount = append(badCount[:len(badCount)-1], 0, 0, 0, 0, 0xfe)
	if _, err := SpatiaLiteDecode(badCount); err == nil {
		t.Fatal("trailing body bytes accepted")
	}
	// Big-endian decoding works.
	big := make([]byte, len(blob))
	big[0] = 0
	big[1] = 0
	binary.BigEndian.PutUint32(big[2:6], 4326)
	for i := 6; i < 38; i += 8 {
		value := math.Float64frombits(binary.LittleEndian.Uint64(blob[i : i+8]))
		binary.BigEndian.PutUint64(big[i:i+8], math.Float64bits(value))
	}
	big[38] = 0x7c
	binary.BigEndian.PutUint32(big[39:43], 1)
	binary.BigEndian.PutUint64(big[43:51], math.Float64bits(1))
	binary.BigEndian.PutUint64(big[51:59], math.Float64bits(2))
	big[59] = 0xfe
	parsed, err := SpatiaLiteDecode(big)
	if err != nil || parsed.SRID != 4326 || parsed.Points[0][0].X != 1 || parsed.Points[0][0].Y != 2 {
		t.Fatalf("big endian decode = %+v, %v", parsed, err)
	}
}
