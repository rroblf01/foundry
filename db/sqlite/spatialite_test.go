package sqlite

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
)

func TestSpatiaLiteSQLFunctions(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "spatialite.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	statements := []string{
		`CREATE TABLE places (id INTEGER PRIMARY KEY, name TEXT NOT NULL, geom BLOB NOT NULL)`,
		`INSERT INTO places (name, geom) VALUES ('inside', GeomFromText('POINT(1 1)', 4326))`,
		`INSERT INTO places (name, geom) VALUES ('outside', GeomFromText('POINT(10 10)', 4326))`,
		`INSERT INTO places (name, geom) VALUES ('edge', GeomFromText('LINESTRING(0 0, 4 4)', 4326))`,
		`INSERT INTO places (name, geom) VALUES ('area', GeomFromText('POLYGON((0 0,0 4,4 4,4 0,0 0))', 4326))`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	rows, err := db.Query(ctx, `SELECT name, AsText(geom), ST_SRID(geom), ST_GeometryType(geom) FROM places WHERE name = 'inside'`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("inside row missing")
	}
	var name, text, geometryType string
	var srid int64
	if err := rows.Scan(&name, &text, &srid, &geometryType); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if name != "inside" || !strings.Contains(text, "POINT(1 1)") || srid != 4326 || geometryType != "POINT" {
		t.Fatalf("selected = %q %q %d %q", name, text, srid, geometryType)
	}
	// The stored value is a valid SpatiaLite geometry BLOB.
	blobRows, err := db.Query(ctx, `SELECT geom FROM places WHERE name = 'inside'`)
	if err != nil {
		t.Fatal(err)
	}
	if !blobRows.Next() {
		t.Fatal("geometry row missing")
	}
	var blob []byte
	if err := blobRows.Scan(&blob); err != nil {
		t.Fatal(err)
	}
	blobRows.Close()
	if len(blob) < 44 || blob[0] != 0x00 || blob[1] != 0x01 || blob[38] != 0x7c || blob[len(blob)-1] != 0xfe {
		t.Fatalf("geometry blob markers = %x", blob[:minInt(len(blob), 45)])
	}
	decoded, err := postgres.SpatiaLiteDecode(blob)
	if err != nil || decoded.Kind != "Point" || decoded.SRID != 4326 || decoded.Points[0][0].X != 1 {
		t.Fatalf("decoded geometry = %+v, %v", decoded, err)
	}

	polygon := `GeomFromText('POLYGON((0 0,0 4,4 4,4 0,0 0))', 4326)`
	rows, err = db.Query(ctx, `SELECT name FROM places WHERE ST_Intersects(geom, `+polygon+`) ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var matched []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		matched = append(matched, value)
	}
	rows.Close()
	if len(matched) != 3 || matched[0] != "inside" || matched[1] != "edge" || matched[2] != "area" {
		t.Fatalf("ST_Intersects matches = %v", matched)
	}
	rows, err = db.Query(ctx, `SELECT COUNT(*) FROM places WHERE ST_Disjoint(geom, `+polygon+`)`)
	if err != nil {
		t.Fatal(err)
	}
	var disjoint int64
	if rows.Next() {
		if err := rows.Scan(&disjoint); err != nil {
			t.Fatal(err)
		}
	}
	rows.Close()
	if disjoint != 1 {
		t.Fatalf("ST_Disjoint count = %d", disjoint)
	}
	rows, err = db.Query(ctx, `SELECT name FROM places WHERE ST_Contains(`+polygon+`, geom) AND ST_GeometryType(geom) = 'POINT'`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("ST_Contains did not find inside point")
	}
	var contained string
	_ = rows.Scan(&contained)
	rows.Close()
	if contained != "inside" {
		t.Fatalf("ST_Contains = %q", contained)
	}
	rows, err = db.Query(ctx, `SELECT COUNT(*) FROM places WHERE ST_Within(geom, `+polygon+`) AND ST_GeometryType(geom) = 'POINT'`)
	if err != nil {
		t.Fatal(err)
	}
	var within int64
	if rows.Next() {
		_ = rows.Scan(&within)
	}
	rows.Close()
	if within != 1 {
		t.Fatalf("ST_Within count = %d", within)
	}

	scalarQueries := []struct {
		sql  string
		want string
	}{
		{`SELECT ST_Intersects(GeomFromText('POINT(1 1)'), ` + polygon + `)`, "1"},
		{`SELECT ST_Intersects(GeomFromText('POINT(9 9)'), ` + polygon + `)`, "0"},
		{`SELECT ST_Equals(GeomFromText('POINT(1 2)'), MakePoint(1, 2))`, "1"},
		{`SELECT ST_Area(` + polygon + `)`, "16"},
		{`SELECT ST_Length(GeomFromText('LINESTRING(0 0,3 4)'))`, "5"},
		{`SELECT ST_Distance(GeomFromText('POINT(0 0)'), GeomFromText('POINT(3 4)'))`, "5"},
		{`SELECT ST_DWithin(GeomFromText('POINT(0 0)'), GeomFromText('POINT(3 4)'), 5)`, "1"},
		{`SELECT ST_DWithin(GeomFromText('POINT(0 0)'), GeomFromText('POINT(3 4)'), 4.9)`, "0"},
		{`SELECT X(GeomFromText('POINT(3 4)'))`, "3"},
		{`SELECT Y(GeomFromText('POINT(3 4)'))`, "4"},
		{`SELECT AsEWKT(GeomFromText('POINT(3 4)', 4326))`, "SRID=4326;POINT(3 4)"},
		{`SELECT ST_IsEmpty(GeomFromText('POINT(3 4)'))`, "0"},
		{`SELECT ST_NumGeometries(GeomFromText('POINT(3 4)'))`, "1"},
		{`SELECT ST_Overlaps(` + polygon + `, GeomFromText('POLYGON((2 2,2 6,6 6,6 2,2 2))'))`, "1"},
		{`SELECT ST_Touches(` + polygon + `, GeomFromText('POLYGON((4 0,4 2,6 2,6 0,4 0))'))`, "1"},
		{`SELECT ST_Covers(` + polygon + `, GeomFromText('POINT(2 2)'))`, "1"},
		{`SELECT ST_CoveredBy(GeomFromText('POINT(2 2)'), ` + polygon + `)`, "1"},
	}
	for _, testCase := range scalarQueries {
		statement := testCase.sql
		rowRows, err := db.Query(ctx, statement)
		if err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
		if !rowRows.Next() {
			rowRows.Close()
			t.Fatalf("%s returned no row", statement)
		}
		var raw any
		if err := rowRows.Scan(&raw); err != nil {
			rowRows.Close()
			t.Fatal(err)
		}
		rowRows.Close()
		got := strings.TrimSpace(formatScalar(raw))
		if got != testCase.want {
			t.Fatalf("%s = %s, want %s", statement, got, testCase.want)
		}
	}

	// UPDATE and DELETE predicates evaluate spatial functions too.
	if _, err := db.Exec(ctx, `UPDATE places SET geom = GeomFromText('POINT(10 10)', 4326) WHERE ST_Intersects(geom, `+polygon+`) AND name = 'inside'`); err != nil {
		t.Fatal(err)
	}
	rows, err = db.Query(ctx, `SELECT ST_Intersects(geom, `+polygon+`) FROM places WHERE name = 'inside'`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("updated row missing")
	}
	var intersects int64
	if err := rows.Scan(&intersects); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if intersects != 0 {
		t.Fatalf("updated geometry still intersects: %d", intersects)
	}
	if _, err := db.Exec(ctx, `DELETE FROM places WHERE ST_Disjoint(geom, `+polygon+`)`); err != nil {
		t.Fatal(err)
	}
	rows, err = db.Query(ctx, `SELECT COUNT(*) FROM places`)
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if rows.Next() {
		_ = rows.Scan(&count)
	}
	rows.Close()
	if count != 2 {
		t.Fatalf("remaining places = %d, want 2", count)
	}
	if _, err := db.Exec(ctx, `INSERT INTO places (name, geom) VALUES ('bad', GeomFromText('NOT GEOMETRY', 4326))`); err == nil {
		t.Fatal("invalid WKT accepted")
	}
	if _, err := db.Query(ctx, `SELECT ST_Intersects(GeomFromText('POINT(1 1)'), 42)`); err == nil {
		t.Fatal("non-geometry argument accepted")
	}
	if _, err := db.Query(ctx, `SELECT ST_Intersects(GeomFromText('POINT(1 1)'))`); err == nil {
		t.Fatal("wrong argument count accepted")
	}
}

func formatScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case bool:
		if typed {
			return "1"
		}
		return "0"
	case []byte:
		return string(typed)
	default:
		return ""
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestSpatiaLiteAdvancedSQLFunctions(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "spatialite-advanced.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	queries := []struct {
		sql  string
		want string
	}{
		{`SELECT ST_NumPoints(GeomFromText('LINESTRING(0 0,1 1,2 2)'))`, "3"},
		{`SELECT ST_Dimension(GeomFromText('POLYGON((0 0,0 2,2 2,2 0,0 0))'))`, "2"},
		{`SELECT ST_AsText(ST_Envelope(GeomFromText('LINESTRING(0 0,4 2)')))`, "POLYGON((0 0, 0 2, 4 2, 4 0, 0 0))"},
		{`SELECT ST_AsText(ST_Centroid(GeomFromText('POLYGON((0 0,0 4,4 4,4 0,0 0))')))`, "POINT(2 2)"},
		{`SELECT ST_SRID(ST_Transform(GeomFromText('POINT(0 0)', 4326), 3857))`, "3857"},
		{`SELECT ST_Area(ST_Union(GeomFromText('POLYGON((0 0,0 2,2 2,2 0,0 0))'), GeomFromText('POLYGON((2 0,2 2,4 2,4 0,2 0))')))`, "8"},
		{`SELECT ST_Area(ST_Intersection(GeomFromText('POLYGON((0 0,0 4,4 4,4 0,0 0))'), GeomFromText('POLYGON((2 2,2 6,6 6,6 2,2 2))')))`, "4"},
		{`SELECT ST_AsText(ST_Translate(MakePoint(1, 2), 3, 4))`, "POINT(4 6)"},
		{`SELECT ST_AsText(ST_Scale(MakePoint(2, 3), 2, 3))`, "POINT(4 9)"},
		{`SELECT ST_AsText(ST_MakeEnvelope(0, 0, 2, 3, 4326))`, "POLYGON((0 0, 0 3, 2 3, 2 0, 0 0))"},
	}
	for _, query := range queries {
		rows, err := db.Query(ctx, query.sql)
		if err != nil {
			t.Fatalf("%s: %v", query.sql, err)
		}
		if !rows.Next() {
			rows.Close()
			t.Fatalf("%s returned no rows", query.sql)
		}
		var raw any
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		got := strings.TrimSpace(formatScalar(raw))
		if got != query.want {
			t.Fatalf("%s = %q, want %q", query.sql, got, query.want)
		}
	}
}
