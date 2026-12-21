package postgres

import (
	"context"
	"fmt"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

func requirePostGIS(t *testing.T) *Pool {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGIS_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_POSTGIS_URL", "set TEST_POSTGIS_URL to run the PostGIS oracle tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDSN: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS postgis`); err != nil {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS extension is not available: %v", err)
	}
	rows, err := pool.Query(ctx, `SELECT postgis_version()`)
	if err != nil {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS is not available: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS version query returned no row")
	}
	var version string
	if err := rows.Scan(&version); err != nil {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS version scan: %v", err)
	}
	if version == "" {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS is not installed")
	}
	return pool
}

func oracleWKT(geometry Geometry) string {
	ring := func(points []Point) string {
		values := make([]string, len(points))
		for i, point := range points {
			values[i] = fmt.Sprintf("%g %g", point.X, point.Y)
		}
		return "(" + strings.Join(values, ", ") + ")"
	}
	if geometry.Kind == "GeometryCollection" {
		parts := make([]string, len(geometry.Parts))
		for i, part := range geometry.Parts {
			parts[i] = oracleWKT(part)
		}
		return "GEOMETRYCOLLECTION(" + strings.Join(parts, ", ") + ")"
	}
	if geometry.Kind == "MultiPolygon" {
		parts := make([]string, len(geometry.Parts))
		for i, part := range geometry.Parts {
			rings := make([]string, len(part.Points))
			for j, points := range part.Points {
				rings[j] = ring(points)
			}
			parts[i] = "(" + strings.Join(rings, ", ") + ")"
		}
		return "MULTIPOLYGON(" + strings.Join(parts, ", ") + ")"
	}
	rings := make([]string, len(geometry.Points))
	for i, points := range geometry.Points {
		rings[i] = ring(points)
	}
	return "POLYGON(" + strings.Join(rings, ", ") + ")"
}

func TestGeometryUnionPostGISOracle(t *testing.T) {
	pool := requirePostGIS(t)
	ctx := context.Background()

	holed := Geometry{Kind: "Polygon", Points: [][]Point{
		{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}, {X: 0, Y: 0}},
		{{X: 1, Y: 1}, {X: 1, Y: 3}, {X: 3, Y: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}},
	}}
	right := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 2, Y: 0}, {X: 2, Y: 4}, {X: 5, Y: 4}, {X: 5, Y: 0}, {X: 2, Y: 0},
	}}}
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 2, Y: 2}, {X: 0, Y: 2}, {X: 0, Y: 0},
	}}}
	triangle := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 2}, {X: 3, Y: 0}, {X: 0, Y: 0},
	}}}
	self := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 2, Y: 1},
		{X: 2, Y: 2}, {X: 1, Y: 2}, {X: 1, Y: 1}, {X: 0, Y: 1}, {X: 0, Y: 0},
	}}}
	other := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1.5, Y: 0.5}, {X: 1.5, Y: 2.5}, {X: 3, Y: 2.5}, {X: 3, Y: 0.5}, {X: 1.5, Y: 0.5},
	}}}
	shape := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 0, Y: 3}, {X: 1, Y: 3}, {X: 1, Y: 1},
		{X: 3, Y: 1}, {X: 3, Y: 0}, {X: 0, Y: 0},
	}}}
	squareAt := func(minX, minY, maxX, maxY float64) Geometry {
		return Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: minX, Y: minY}, {X: minX, Y: maxY}, {X: maxX, Y: maxY}, {X: maxX, Y: minY}, {X: minX, Y: minY},
		}}}
	}
	multi := Geometry{Kind: "MultiPolygon", Parts: []Geometry{
		squareAt(0, 0, 2, 2),
		squareAt(3, 0, 5, 2),
	}}
	overlappingMulti := Geometry{Kind: "MultiPolygon", Parts: []Geometry{
		squareAt(1, 1, 2.5, 2.5),
		squareAt(4, -1, 6, 1),
	}}
	collection := Geometry{Kind: "GeometryCollection", Parts: []Geometry{
		squareAt(0, 0, 2, 2),
		squareAt(2, 0, 4, 2),
	}}

	cases := []struct {
		name string
		a    Geometry
		b    Geometry
	}{
		{"overlapping squares", square, Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: 1, Y: 1}, {X: 3, Y: 1}, {X: 3, Y: 3}, {X: 1, Y: 3}, {X: 1, Y: 1},
		}}}},
		{"non-convex", shape, Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: 2, Y: 0.5}, {X: 2, Y: 2.5}, {X: 4, Y: 2.5}, {X: 4, Y: 0.5}, {X: 2, Y: 0.5},
		}}}},
		{"partial hole", holed, right},
		{"multiple shared vertices", square, triangle},
		{"self-tangent ring", self, other},
		{"disjoint", square, Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: 4, Y: 4}, {X: 5, Y: 4}, {X: 5, Y: 5}, {X: 4, Y: 5}, {X: 4, Y: 4},
		}}}},
		{"overlapping multipolygons", multi, overlappingMulti},
		{"geometry collection", collection, squareAt(1, 1, 3, 3)},
		{"multipolygon with disjoint polygon", multi, squareAt(10, 10, 12, 12)},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			union, err := test.a.Union(test.b)
			if err != nil {
				t.Fatalf("Union: %v", err)
			}
			rows, err := pool.Query(ctx, `
				SELECT ST_Area(ST_Union(
					ST_CollectionExtract(ST_MakeValid(ST_GeomFromText($1, 0)), 3),
					ST_CollectionExtract(ST_MakeValid(ST_GeomFromText($2, 0)), 3)
				))`, oracleWKT(test.a), oracleWKT(test.b))
			if err != nil {
				t.Fatalf("oracle union: %v", err)
			}
			var want float64
			if !rows.Next() {
				rows.Close()
				t.Fatal("oracle union returned no row")
			}
			if err := rows.Scan(&want); err != nil {
				rows.Close()
				t.Fatalf("oracle area: %v", err)
			}
			rows.Close()
			if math.Abs(union.Area()-want) > 1e-6*math.Max(1, math.Abs(want)) {
				t.Fatalf("area = %v, PostGIS = %v", union.Area(), want)
			}

			rows, err = pool.Query(ctx, `
				SELECT ST_Area(ST_SymDifference(
					ST_Union(
						ST_CollectionExtract(ST_MakeValid(ST_GeomFromText($1, 0)), 3),
						ST_CollectionExtract(ST_MakeValid(ST_GeomFromText($2, 0)), 3)
					),
					ST_CollectionExtract(ST_MakeValid(ST_GeomFromText($3, 0)), 3)
				))`, oracleWKT(test.a), oracleWKT(test.b), oracleWKT(union))
			if err != nil {
				t.Fatalf("oracle symmetric difference: %v", err)
			}
			var difference float64
			if !rows.Next() {
				rows.Close()
				t.Fatal("oracle symmetric difference returned no row")
			}
			if err := rows.Scan(&difference); err != nil {
				rows.Close()
				t.Fatalf("oracle difference: %v", err)
			}
			rows.Close()
			if difference > 1e-6*math.Max(1, math.Abs(want)) {
				t.Fatalf("symmetric difference = %v, want 0", difference)
			}
		})
	}
}

func TestGeometryUnionRandomPostGISOracle(t *testing.T) {
	pool := requirePostGIS(t)
	ctx := context.Background()
	rng := rand.New(rand.NewSource(20261214))
	randomPolygon := func() Geometry {
		centerX := rng.Float64() * 4
		centerY := rng.Float64() * 4
		vertices := 4 + rng.Intn(5)
		ring := make([]Point, 0, vertices+1)
		for i := 0; i < vertices; i++ {
			angle := 2*math.Pi*float64(i)/float64(vertices) + (rng.Float64()-0.5)*0.3
			radius := 0.4 + rng.Float64()*1.4
			ring = append(ring, Point{
				X: centerX + radius*math.Cos(angle),
				Y: centerY + radius*math.Sin(angle),
			})
		}
		ring = append(ring, ring[0])
		return Geometry{Kind: "Polygon", Points: [][]Point{ring}}
	}
	for i := 0; i < 100; i++ {
		a := randomPolygon()
		b := randomPolygon()
		union, err := a.Union(b)
		if err != nil {
			t.Fatalf("case %d: Union(%s, %s): %v", i, oracleWKT(a), oracleWKT(b), err)
		}
		rows, err := pool.Query(ctx, `
			SELECT ST_Area(ST_SymDifference(
				ST_Union(ST_MakeValid(ST_GeomFromText($1, 0)), ST_MakeValid(ST_GeomFromText($2, 0))),
				ST_MakeValid(ST_GeomFromText($3, 0))
			))`, oracleWKT(a), oracleWKT(b), oracleWKT(union))
		if err != nil {
			t.Fatalf("case %d: oracle: %v", i, err)
		}
		if !rows.Next() {
			rows.Close()
			t.Fatalf("case %d: oracle returned no rows", i)
		}
		var difference float64
		if err := rows.Scan(&difference); err != nil {
			rows.Close()
			t.Fatalf("case %d: scan: %v", i, err)
		}
		rows.Close()
		if difference > 1e-6 {
			t.Fatalf("case %d: symmetric difference %g for union %s", i, difference, oracleWKT(union))
		}
	}
}
