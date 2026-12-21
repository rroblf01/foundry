package postgres

import (
	"bytes"
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"math"
	"strings"
	"testing"
	"time"
)

func TestDecodeExtendedTypes(t *testing.T) {
	numbers, err := decodeText(oidInt4Array, []byte("{1,2,NULL}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers.([]any); len(got) != 3 || got[0] != int64(1) || got[1] != int64(2) || got[2] != nil {
		t.Fatalf("int array = %#v", got)
	}
	text, err := decodeText(oidTextArray, []byte(`{"a,b","c\\d",NULL}`))
	if err != nil {
		t.Fatal(err)
	}
	values := text.([]any)
	if len(values) != 3 || values[0] != "a,b" || values[1] != `c\d` || values[2] != nil {
		t.Fatalf("text array = %#v", values)
	}
	if uuid, err := decodeText(oidUUID, []byte("123e4567-e89b-12d3-a456-426614174000")); err != nil || uuid != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("uuid = %#v, %v", uuid, err)
	}
	if data, err := decodeText(oidJSONB, []byte(`{"a":1}`)); err != nil || !bytes.Equal(data.([]byte), []byte(`{"a":1}`)) {
		t.Fatalf("jsonb = %#v, %v", data, err)
	}
	if inet, err := decodeText(oidInet, []byte("192.0.2.1")); err != nil || inet != "192.0.2.1" {
		t.Fatalf("inet = %#v, %v", inet, err)
	}
}

func TestEncodeExtendedTypes(t *testing.T) {
	if encoded, err := encodeText([]string{"a", "b,c"}); err != nil || string(encoded) != `{a,"b,c"}` {
		t.Fatalf("text array = %q, %v", encoded, err)
	}
	if encoded, err := encodeText([]int64{1, 2}); err != nil || string(encoded) != "{1,2}" {
		t.Fatalf("int array = %q, %v", encoded, err)
	}
	var id [16]byte
	for i := range id {
		id[i] = byte(i)
	}
	if encoded, err := encodeText(id); err != nil || string(encoded) != "00010203-0405-0607-0809-0a0b0c0d0e0f" {
		t.Fatalf("uuid = %q, %v", encoded, err)
	}
}

func TestIntegrationExtendedTypes(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_type_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_type_test (
		id UUID PRIMARY KEY,
		tags TEXT[] NOT NULL,
		nums INTEGER[],
		addr INET,
		meta JSONB,
		day DATE,
		at TIMESTAMPTZ
	)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_type_test`)
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 12, 12, 10, 30, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_type_test (id, tags, nums, addr, meta, day, at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		"123e4567-e89b-12d3-a456-426614174000", []string{"go", "db"}, []int64{1, 2, 3},
		"192.0.2.1", `{"ok":true}`, day, at); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT id, tags, nums, addr, meta, day, at FROM foundry_type_test`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("no row")
	}
	var id string
	var tags []string
	var nums []int64
	var addr string
	var meta []byte
	var gotDay, gotAt time.Time
	if err := rows.Scan(&id, &tags, &nums, &addr, &meta, &gotDay, &gotAt); err != nil {
		t.Fatal(err)
	}
	if id != "123e4567-e89b-12d3-a456-426614174000" || len(tags) != 2 || tags[0] != "go" || len(nums) != 3 || nums[2] != 3 || addr != "192.0.2.1" {
		t.Fatalf("row = %q %v %v %q", id, tags, nums, addr)
	}
	if !bytes.Equal(meta, []byte(`{"ok": true}`)) && !bytes.Equal(meta, []byte(`{"ok":true}`)) {
		t.Fatalf("meta = %s", meta)
	}
	if !gotDay.Equal(day) || !gotAt.Equal(at) {
		t.Fatalf("dates = %v / %v", gotDay, gotAt)
	}
}

func TestIntegrationExtensionTypes(t *testing.T) {
	setup := requireDB(t)
	ctx := context.Background()
	for _, extension := range []string{"hstore", "citext", "ltree"} {
		if _, err := setup.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS `+extension); err != nil {
			testenv.Skip(t, "TEST_DATABASE_URL", "extension %s unavailable: %v", extension, err)
		}
	}
	setup.Close()
	pool, err := OpenDSN(ctx, integrationDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_extension_types`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_extension_types (
		id INTEGER PRIMARY KEY,
		attrs hstore,
		label citext,
		path ltree,
		tags hstore[]
	)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_extension_types`)
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_extension_types (id, attrs, label, path, tags) VALUES ($1, $2::hstore, $3::citext, $4::ltree, $5::hstore[])`,
		1, map[string]string{"color": "blue", "size": "L"}, "MixedCase", "Top.Science.Astronomy",
		[]map[string]string{{"a": "1"}, {"b": "2"}}); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT attrs, label, path, tags FROM foundry_extension_types WHERE label = 'mixedcase'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("extension row not found")
	}
	var attrs map[string]*string
	var label, path string
	var tags []map[string]*string
	if err := rows.Scan(&attrs, &label, &path, &tags); err != nil {
		t.Fatal(err)
	}
	if len(attrs) != 2 || attrs["color"] == nil || *attrs["color"] != "blue" || attrs["size"] == nil || *attrs["size"] != "L" {
		t.Fatalf("hstore = %#v", attrs)
	}
	if label != "MixedCase" || path != "Top.Science.Astronomy" {
		t.Fatalf("citext/ltree = %q / %q", label, path)
	}
	if len(tags) != 2 || tags[0]["a"] == nil || *tags[0]["a"] != "1" {
		t.Fatalf("hstore array = %#v", tags)
	}
}

func TestIntegrationUnknownTypeFallsBackToText(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_enum_types`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP TYPE IF EXISTS foundry_mood`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TYPE foundry_mood AS ENUM ('happy', 'sad')`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TYPE IF EXISTS foundry_mood`)
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_enum_types (id INTEGER PRIMARY KEY, mood foundry_mood)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_enum_types`)
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_enum_types (id, mood) VALUES (1, 'happy')`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT mood FROM foundry_enum_types`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("enum row missing")
	}
	var mood string
	if err := rows.Scan(&mood); err != nil {
		t.Fatal(err)
	}
	if mood != "happy" {
		t.Fatalf("mood = %q", mood)
	}
}

func TestIntegrationCustomTypeDecoder(t *testing.T) {
	setup := requireDB(t)
	ctx := context.Background()
	if _, err := setup.Exec(ctx, `DROP TABLE IF EXISTS foundry_decoder_types`); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec(ctx, `DROP TYPE IF EXISTS foundry_decoder_mood`); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec(ctx, `CREATE TYPE foundry_decoder_mood AS ENUM ('happy', 'sad')`); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec(ctx, `CREATE TABLE foundry_decoder_types (id INTEGER PRIMARY KEY, mood foundry_decoder_mood)`); err != nil {
		t.Fatal(err)
	}
	setup.Close()
	cfg, err := ParseDSN(integrationDSN())
	if err != nil {
		t.Fatal(err)
	}
	cfg.TypeDecoders = map[string]TypeDecoder{
		"foundry_decoder_mood": func(raw []byte) (any, error) {
			return "decoded:" + string(raw), nil
		},
	}
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_decoder_types`)
	defer pool.Exec(context.Background(), `DROP TYPE IF EXISTS foundry_decoder_mood`)
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_decoder_types (id, mood) VALUES (1, 'happy')`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT mood FROM foundry_decoder_types`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("decoder row missing")
	}
	var mood string
	if err := rows.Scan(&mood); err != nil {
		t.Fatal(err)
	}
	if mood != "decoded:happy" {
		t.Fatalf("mood = %q", mood)
	}
}

func TestVectorTextCodec(t *testing.T) {
	value, err := decodeTextAs(0, typeInfo{name: "vector"}, []byte("[1,2.5,-3]"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	vector, ok := value.(Vector)
	if !ok || len(vector) != 3 || vector[0] != 1 || vector[1] != 2.5 || vector[2] != -3 {
		t.Fatalf("vector = %#v", value)
	}
	encoded, err := encodeText(Vector{1, 2.5, -3})
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != "[1,2.5,-3]" {
		t.Fatalf("encoded = %q", encoded)
	}
	if _, err := decodeTextAs(0, typeInfo{name: "vector"}, []byte("bad"), nil, nil); err == nil {
		t.Fatal("invalid vector accepted")
	}
}

func TestGeometryTextCodec(t *testing.T) {
	ewkb := "0101000020E6100000000000000000F03F0000000000000040"
	value, err := decodeTextAs(0, typeInfo{name: "geometry"}, []byte(ewkb), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	geometry, ok := value.(Geometry)
	if !ok || geometry.SRID != 4326 || geometry.Kind != "Point" || geometry.String() != strings.ToLower(ewkb) {
		t.Fatalf("geometry = %#v", value)
	}
	if len(geometry.Points) != 1 || len(geometry.Points[0]) != 1 ||
		geometry.Points[0][0].X != 1 || geometry.Points[0][0].Y != 2 {
		t.Fatalf("point = %#v", geometry.Points)
	}
	lineHex := "010200000002000000000000000000F03F000000000000004000000000000008400000000000001040"
	lineValue, err := decodeTextAs(0, typeInfo{name: "geometry"}, []byte(lineHex), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	line := lineValue.(Geometry)
	if line.Kind != "LineString" || len(line.Points) != 1 || len(line.Points[0]) != 2 ||
		line.Points[0][1].X != 3 || line.Points[0][1].Y != 4 {
		t.Fatalf("line = %#v", line)
	}
	multiHex := "0104000000020000000101000000000000000000F03F0000000000000040010100000000000000000008400000000000001040"
	multiValue, err := decodeTextAs(0, typeInfo{name: "geometry"}, []byte(multiHex), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	multi := multiValue.(Geometry)
	if multi.Kind != "MultiPoint" || len(multi.Parts) != 2 || multi.Parts[1].Kind != "Point" ||
		multi.Parts[1].Points[0][0].X != 3 || multi.Parts[1].Points[0][0].Y != 4 {
		t.Fatalf("multi = %#v", multi)
	}
	if minX, minY, maxX, maxY, ok := multi.BoundingBox(); !ok || minX != 1 || minY != 2 || maxX != 3 || maxY != 4 {
		t.Fatalf("multi bbox = %v %v %v %v %v", minX, minY, maxX, maxY, ok)
	}
	encoded, err := encodeText(geometry)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != strings.ToLower(ewkb) {
		t.Fatalf("encoded = %q", encoded)
	}
	if _, err := decodeTextAs(0, typeInfo{name: "geometry"}, []byte("zz"), nil, nil); err == nil {
		t.Fatal("invalid geometry accepted")
	}
}

func TestGeometryZAndM(t *testing.T) {
	decode := func(hexText string) Geometry {
		t.Helper()
		value, err := decodeTextAs(0, typeInfo{name: "geometry"}, []byte(hexText), nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", hexText, err)
		}
		return value.(Geometry)
	}

	pointZ := decode("0101000080000000000000F03F00000000000000400000000000000840")
	if pointZ.Kind != "Point" || !pointZ.HasZ || pointZ.HasM {
		t.Fatalf("pointZ = %#v", pointZ)
	}
	if p := pointZ.Points[0][0]; p.X != 1 || p.Y != 2 || p.Z != 3 {
		t.Fatalf("pointZ coords = %#v", p)
	}

	pointM := decode("0101000040000000000000F03F00000000000000400000000000001040")
	if !pointM.HasM || pointM.HasZ {
		t.Fatalf("pointM = %#v", pointM)
	}
	if p := pointM.Points[0][0]; p.M != 4 {
		t.Fatalf("pointM coords = %#v", p)
	}

	pointZM := decode("01010000C0000000000000F03F000000000000004000000000000008400000000000001040")
	if !pointZM.HasZ || !pointZM.HasM {
		t.Fatalf("pointZM = %#v", pointZM)
	}
	if p := pointZM.Points[0][0]; p.Z != 3 || p.M != 4 {
		t.Fatalf("pointZM coords = %#v", p)
	}
	if pointZ.Dimensions() != 3 || pointM.Dimensions() != 3 || pointZM.Dimensions() != 4 {
		t.Fatalf("dimensions = %d/%d/%d", pointZ.Dimensions(), pointM.Dimensions(), pointZM.Dimensions())
	}
	multiZ := decode("0104000080010000000101000080000000000000F03F00000000000000400000000000000840")
	if multiZ.Kind != "MultiPoint" || !multiZ.HasZ || len(multiZ.Parts) != 1 {
		t.Fatalf("multiZ = %#v", multiZ)
	}
	part := multiZ.Parts[0]
	if part.Kind != "Point" || !part.HasZ || part.Points[0][0].Z != 3 {
		t.Fatalf("multiZ part = %#v", part)
	}
	if pointZ.Code != 1 || pointZM.Code != 1 || multiZ.Code != 4 {
		t.Fatalf("codes = %d/%d/%d", pointZ.Code, pointZM.Code, multiZ.Code)
	}
	if pointZM.IsEmpty() || pointZM.IsCollection() || !pointZM.Is3D() ||
		pointZM.NumGeometries() != 1 || pointZM.NumPoints() != 1 {
		t.Fatalf("point metadata = empty=%v collection=%v 3d=%v geoms=%d points=%d",
			pointZM.IsEmpty(), pointZM.IsCollection(), pointZM.Is3D(), pointZM.NumGeometries(), pointZM.NumPoints())
	}
	if !multiZ.IsCollection() || multiZ.NumGeometries() != 1 || multiZ.NumPoints() != 1 || multiZ.IsEmpty() {
		t.Fatalf("multi metadata = collection=%v geoms=%d points=%d empty=%v",
			multiZ.IsCollection(), multiZ.NumGeometries(), multiZ.NumPoints(), multiZ.IsEmpty())
	}
	if !(Geometry{}).IsEmpty() || (Geometry{}).NumGeometries() != 0 {
		t.Fatal("zero geometry is not empty")
	}
}

func TestGeometryTopology(t *testing.T) {
	square := Geometry{
		Kind: "Polygon",
		Points: [][]Point{{
			{X: 0, Y: 0}, {X: 0, Y: 2}, {X: 2, Y: 2}, {X: 2, Y: 0}, {X: 0, Y: 0},
		}},
	}
	if square.Area() != 4 || square.Length() != 8 {
		t.Fatalf("square area/length = %v/%v", square.Area(), square.Length())
	}
	inside := Geometry{Kind: "Point", Points: [][]Point{{{X: 1, Y: 1}}}}
	outside := Geometry{Kind: "Point", Points: [][]Point{{{X: 3, Y: 3}}}}
	if !square.Contains(inside) || square.Contains(outside) {
		t.Fatal("polygon containment is wrong")
	}
	line := Geometry{Kind: "LineString", Points: [][]Point{{{X: 0, Y: 0}, {X: 3, Y: 4}}}}
	if line.Length() != 5 {
		t.Fatalf("line length = %v", line.Length())
	}
	second := square
	for i := range second.Points {
		for j := range second.Points[i] {
			second.Points[i][j].X += 10
		}
	}
	multi := Geometry{Kind: "MultiPolygon", Parts: []Geometry{square, second}}
	if multi.Area() != 8 || multi.Length() != 16 {
		t.Fatalf("multi area/length = %v/%v", multi.Area(), multi.Length())
	}
	if !multi.Contains(Geometry{Kind: "Point", Points: [][]Point{{{X: 11, Y: 1}}}}) {
		t.Fatal("multi polygon containment failed")
	}
	holed := Geometry{
		Kind: "Polygon",
		Points: [][]Point{
			{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}, {X: 0, Y: 0}},
			{{X: 1, Y: 1}, {X: 1, Y: 3}, {X: 3, Y: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}},
		},
	}
	if holed.Area() != 12 {
		t.Fatalf("holed area = %v", holed.Area())
	}
	if holed.Contains(Geometry{Kind: "Point", Points: [][]Point{{{X: 2, Y: 2}}}}) {
		t.Fatal("point in hole was contained")
	}
	if !holed.Contains(Geometry{Kind: "Point", Points: [][]Point{{{X: 0.5, Y: 0.5}}}}) {
		t.Fatal("point in shell was not contained")
	}
	insideHole := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1.5, Y: 1.5}, {X: 1.5, Y: 2.5}, {X: 2.5, Y: 2.5}, {X: 2.5, Y: 1.5}, {X: 1.5, Y: 1.5},
	}}}
	if result, err := holed.Intersection(insideHole); err != nil || !result.IsEmpty() {
		t.Fatalf("intersection in hole = %+v, %v", result, err)
	}
	partialHole := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0.5, Y: 0.5}, {X: 0.5, Y: 1.5}, {X: 1.5, Y: 1.5}, {X: 1.5, Y: 0.5}, {X: 0.5, Y: 0.5},
	}}}
	partial, err := holed.Intersection(partialHole)
	if err != nil || partial.Kind != "Polygon" || math.Abs(partial.Area()-0.75) > 1e-9 {
		t.Fatalf("partial hole intersection = %+v, %v", partial, err)
	}
}

func TestGeometryDistanceAndIntersects(t *testing.T) {
	point := func(x, y float64) Geometry {
		return Geometry{Kind: "Point", Points: [][]Point{{{X: x, Y: y}}}}
	}
	square := func(minX, minY, maxX, maxY float64) Geometry {
		return Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: minX, Y: minY}, {X: minX, Y: maxY}, {X: maxX, Y: maxY}, {X: maxX, Y: minY}, {X: minX, Y: minY},
		}}}
	}
	if distance := point(0, 0).Distance(point(3, 4)); distance != 5 {
		t.Fatalf("point distance = %v", distance)
	}
	left := square(0, 0, 2, 2)
	right := square(4, 0, 6, 2)
	if left.Intersects(right) || left.Distance(right) != 2 {
		t.Fatalf("disjoint squares = %v/%v", left.Intersects(right), left.Distance(right))
	}
	if !left.Contains(point(1, 1)) || !left.Intersects(point(1, 1)) || left.Distance(point(1, 1)) != 0 {
		t.Fatal("contained point topology failed")
	}
	overlap := square(1, 1, 3, 3)
	if !left.Intersects(overlap) || left.Distance(overlap) != 0 {
		t.Fatalf("overlapping squares = %v/%v", left.Intersects(overlap), left.Distance(overlap))
	}
	line := Geometry{Kind: "LineString", Points: [][]Point{{{X: -1, Y: 1}, {X: 3, Y: 1}}}}
	if !line.Intersects(left) {
		t.Fatal("crossing line did not intersect polygon")
	}
	parallelA := Geometry{Kind: "LineString", Points: [][]Point{{{X: 0, Y: 0}, {X: 10, Y: 0}}}}
	parallelB := Geometry{Kind: "LineString", Points: [][]Point{{{X: 0, Y: 5}, {X: 10, Y: 5}}}}
	if distance := parallelA.Distance(parallelB); distance != 5 {
		t.Fatalf("parallel distance = %v", distance)
	}
	if distance := parallelA.Distance(point(5, 3)); distance != 3 {
		t.Fatalf("point-to-line distance = %v", distance)
	}
	empty := Geometry{}
	if !math.IsInf(empty.Distance(left), 1) {
		t.Fatalf("empty distance = %v", empty.Distance(left))
	}
}

func TestGeometryTransformAndBooleanOps(t *testing.T) {
	square := func(minX, minY, maxX, maxY float64) Geometry {
		return Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: minX, Y: minY}, {X: minX, Y: maxY}, {X: maxX, Y: maxY}, {X: maxX, Y: minY}, {X: minX, Y: minY},
		}}}
	}
	world := Geometry{SRID: 4326, Kind: "Point", Points: [][]Point{{{X: 180, Y: 0}}}}
	mercator, err := world.TransformSRID(3857)
	if err != nil {
		t.Fatal(err)
	}
	if mercator.SRID != 3857 || math.Abs(mercator.Points[0][0].X-20037508.342789244) > 1e-6 || mercator.Points[0][0].Y != 0 {
		t.Fatalf("mercator = %#v", mercator.Points)
	}
	roundTrip, err := mercator.TransformSRID(4326)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(roundTrip.Points[0][0].X-180) > 1e-9 || math.Abs(roundTrip.Points[0][0].Y) > 1e-9 {
		t.Fatalf("round trip = %#v", roundTrip.Points)
	}
	if _, err := world.TransformSRID(27700); err == nil {
		t.Fatal("unsupported SRID transform succeeded")
	}

	small := square(0, 0, 1, 1)
	big := square(0, 0, 2, 2)
	union, err := small.Union(big)
	if err != nil || !union.Contains(small) || union.Area() != 4 {
		t.Fatalf("contained union = %+v, %v", union, err)
	}
	left := square(0, 0, 2, 2)
	right := square(4, 0, 6, 2)
	union, err = left.Union(right)
	if err != nil || union.Kind != "MultiPolygon" || len(union.Parts) != 2 {
		t.Fatalf("disjoint union = %+v, %v", union, err)
	}
	overlap := square(1, 1, 3, 3)
	merged, err := left.Union(overlap)
	if err != nil || merged.Kind != "Polygon" || math.Abs(merged.Area()-7) > 1e-9 {
		t.Fatalf("overlapping union = %+v, %v", merged, err)
	}
	intersection, err := left.Intersection(overlap)
	if err != nil || intersection.Kind != "Polygon" || math.Abs(intersection.Area()-1) > 1e-9 {
		t.Fatalf("intersection = %+v, %v", intersection, err)
	}
	empty, err := left.Intersection(right)
	if err != nil || !empty.IsEmpty() {
		t.Fatalf("disjoint intersection = %+v, %v", empty, err)
	}
}

func TestGeometryNonConvexUnion(t *testing.T) {
	shape := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 0, Y: 3}, {X: 1, Y: 3}, {X: 1, Y: 1},
		{X: 3, Y: 1}, {X: 3, Y: 0}, {X: 0, Y: 0},
	}}}
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 2, Y: 0.5}, {X: 2, Y: 2.5}, {X: 4, Y: 2.5}, {X: 4, Y: 0.5}, {X: 2, Y: 0.5},
	}}}
	union, err := shape.Union(square)
	if err != nil || union.Kind != "Polygon" || math.Abs(union.Area()-8.5) > 1e-9 {
		t.Fatalf("non-convex union = %+v, %v", union, err)
	}
}

func TestGeometryUnionMultipleIntersections(t *testing.T) {
	vertical := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 0, Y: 3}, {X: 1, Y: 3}, {X: 1, Y: 0}, {X: 0, Y: 0},
	}}}
	horizontal := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: -1, Y: 1}, {X: -1, Y: 2}, {X: 2, Y: 2}, {X: 2, Y: 1}, {X: -1, Y: 1},
	}}}
	union, err := vertical.Union(horizontal)
	if err != nil || union.Kind != "Polygon" || math.Abs(union.Area()-5) > 1e-9 {
		t.Fatalf("multiple intersection union = %+v, %v", union, err)
	}
}

func TestGeometryUnionNonRectilinearMultipleIntersections(t *testing.T) {
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: -1, Y: -1}, {X: -1, Y: 1}, {X: 1, Y: 1}, {X: 1, Y: -1}, {X: -1, Y: -1},
	}}}
	diamond := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 1.5}, {X: 1.5, Y: 0}, {X: 0, Y: -1.5}, {X: -1.5, Y: 0}, {X: 0, Y: 1.5},
	}}}
	union, err := square.Union(diamond)
	if err != nil {
		t.Fatalf("non-rectilinear union: %v", err)
	}
	if union.Kind != "Polygon" {
		t.Fatalf("union kind = %q, want Polygon", union.Kind)
	}
	if math.Abs(union.Area()-5) > 1e-9 {
		t.Fatalf("union area = %v, want 5", union.Area())
	}
	if len(union.Points) != 1 || len(union.Points[0]) != 17 {
		t.Fatalf("union ring = %d rings / %d points, want 1/17: %+v", len(union.Points), len(union.Points[0]), union.Points)
	}
	for _, want := range []Point{{X: 0, Y: 1.5}, {X: 1, Y: 1}, {X: 1.5, Y: 0}, {X: 0, Y: -1.5}, {X: -1.5, Y: 0}} {
		found := false
		for _, point := range union.Points[0] {
			if samePoint(point, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("union ring misses vertex %+v: %+v", want, union.Points[0])
		}
	}
	for _, point := range []Point{{X: 0, Y: 1.2}, {X: 0.9, Y: 0}, {X: -0.9, Y: 0.9}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses interior point %+v", point)
		}
	}
	if union.Contains(Geometry{Kind: "Point", Points: [][]Point{{{X: 0.5, Y: 1.2}}}}) {
		t.Fatal("union filled the concavity between the square and the diamond")
	}
}

func TestGeometryUnionWithHoles(t *testing.T) {
	holed := Geometry{Kind: "Polygon", Points: [][]Point{
		{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}, {X: 0, Y: 0}},
		{{X: 1, Y: 1}, {X: 1, Y: 3}, {X: 3, Y: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}},
	}}
	extension := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 3.5, Y: 0.5}, {X: 3.5, Y: 2.5}, {X: 5, Y: 2.5}, {X: 5, Y: 0.5}, {X: 3.5, Y: 0.5},
	}}}
	union, err := holed.Union(extension)
	if err != nil {
		t.Fatalf("union with holes: %v", err)
	}
	if union.Kind != "Polygon" || len(union.Points) != 2 {
		t.Fatalf("union = %#v, want a polygon with one hole", union)
	}
	if math.Abs(union.Area()-14) > 1e-9 {
		t.Fatalf("union area = %v, want 14", union.Area())
	}
	if union.Contains(Geometry{Kind: "Point", Points: [][]Point{{{X: 2, Y: 2}}}}) {
		t.Fatal("union filled the untouched hole")
	}
	for _, point := range []Point{{X: 0.5, Y: 0.5}, {X: 4.5, Y: 1.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v: %+v", point, union.Points)
		}
	}
}

func TestGeometryUnionFillsHole(t *testing.T) {
	holed := Geometry{Kind: "Polygon", Points: [][]Point{
		{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}, {X: 0, Y: 0}},
		{{X: 1, Y: 1}, {X: 1, Y: 3}, {X: 3, Y: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}},
	}}
	filler := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0.5, Y: 0.5}, {X: 0.5, Y: 3.5}, {X: 4.5, Y: 3.5}, {X: 4.5, Y: 0.5}, {X: 0.5, Y: 0.5},
	}}}
	union, err := holed.Union(filler)
	if err != nil {
		t.Fatalf("union filling hole: %v", err)
	}
	if union.Kind != "Polygon" || len(union.Points) != 1 {
		t.Fatalf("union = %#v, want a polygon without holes", union)
	}
	if math.Abs(union.Area()-17.5) > 1e-9 {
		t.Fatalf("union area = %v, want 17.5", union.Area())
	}
	for _, point := range []Point{{X: 2, Y: 2}, {X: 4.4, Y: 2}, {X: 0.5, Y: 0.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v", point)
		}
	}
}

func TestGeometryUnionSharedEdge(t *testing.T) {
	above := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 1, Y: 1}, {X: 0, Y: 0},
	}}}
	below := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 1, Y: -1}, {X: 0, Y: 0},
	}}}
	union, err := above.Union(below)
	if err != nil {
		t.Fatalf("shared edge union: %v", err)
	}
	if union.Kind != "Polygon" || math.Abs(union.Area()-2) > 1e-9 {
		t.Fatalf("union = %#v, want a polygon of area 2", union)
	}
	for _, point := range []Point{{X: 1, Y: 0.5}, {X: 1, Y: -0.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v", point)
		}
	}
}

func TestGeometryUnionTouchingVertex(t *testing.T) {
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 0, Y: 2}, {X: 2, Y: 2}, {X: 2, Y: 0}, {X: 0, Y: 0},
	}}}
	triangle := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1, Y: 2}, {X: 2, Y: 3}, {X: 0, Y: 3}, {X: 1, Y: 2},
	}}}
	union, err := square.Union(triangle)
	if err != nil {
		t.Fatalf("touching vertex union: %v", err)
	}
	if union.Kind != "MultiPolygon" || len(union.Parts) != 2 {
		t.Fatalf("union = %#v, want a two-part multipolygon", union)
	}
	if math.Abs(union.Area()-5) > 1e-9 {
		t.Fatalf("union area = %v, want 5", union.Area())
	}
	for _, point := range []Point{{X: 0.5, Y: 1}, {X: 1, Y: 2.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v", point)
		}
	}
}

func TestGeometryUnionPartialCollinearOverlap(t *testing.T) {
	upper := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 4, Y: 0}, {X: 4, Y: 2}, {X: 0, Y: 2}, {X: 0, Y: 0},
	}}}
	lower := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1, Y: 0}, {X: 3, Y: 0}, {X: 3.5, Y: -2}, {X: 0.5, Y: -2}, {X: 1, Y: 0},
	}}}
	union, err := upper.Union(lower)
	if err != nil {
		t.Fatalf("partial collinear union: %v", err)
	}
	if union.Kind != "Polygon" || len(union.Points) != 1 {
		t.Fatalf("union = %#v, want a single polygon", union)
	}
	if math.Abs(union.Area()-13) > 1e-9 {
		t.Fatalf("union area = %v, want 13", union.Area())
	}
	for _, point := range []Point{{X: 0.5, Y: 1}, {X: 2, Y: -1}, {X: 3.2, Y: -1}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v: %+v", point, union.Points)
		}
	}
}

func TestGeometryUnionTJunction(t *testing.T) {
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 2, Y: 2}, {X: 0, Y: 2}, {X: 0, Y: 0},
	}}}
	triangle := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1, Y: 0}, {X: 0.5, Y: -1}, {X: 1.8, Y: 1}, {X: 1, Y: 0},
	}}}
	union, err := square.Union(triangle)
	if err != nil {
		t.Fatalf("t-junction union: %v", err)
	}
	if union.Kind != "Polygon" || math.Abs(union.Area()-4.075) > 1e-9 {
		t.Fatalf("union = %#v, want a polygon of area 4.075", union)
	}
	for _, point := range []Point{{X: 1.05, Y: -0.1}, {X: 0.5, Y: 1}, {X: 1.5, Y: 0.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v: %+v", point, union.Points)
		}
	}
}

func TestGeometryUnionPartialHoleOverlap(t *testing.T) {
	holed := Geometry{Kind: "Polygon", Points: [][]Point{
		{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}, {X: 0, Y: 0}},
		{{X: 1, Y: 1}, {X: 1, Y: 3}, {X: 3, Y: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}},
	}}
	right := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 2, Y: 0}, {X: 2, Y: 4}, {X: 5, Y: 4}, {X: 5, Y: 0}, {X: 2, Y: 0},
	}}}
	union, err := holed.Union(right)
	if err != nil {
		t.Fatalf("partial hole union: %v", err)
	}
	if union.Kind != "Polygon" || len(union.Points) != 2 {
		t.Fatalf("union = %#v, want a polygon with one remaining hole", union)
	}
	if math.Abs(union.Area()-18) > 1e-9 {
		t.Fatalf("union area = %v, want 18", union.Area())
	}
	if math.Abs(math.Abs(signedArea(union.Points[1]))-2) > 1e-9 {
		t.Fatalf("remaining hole area = %v, want 2", math.Abs(signedArea(union.Points[1])))
	}
	for _, point := range []Point{{X: 1.5, Y: 2}, {X: 2.5, Y: 2}, {X: 4.5, Y: 2}} {
		contained := union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}})
		want := point.X > 2
		if contained != want {
			t.Fatalf("contains(%+v) = %v, want %v", point, contained, want)
		}
	}
}

func TestGeometryUnionMultipleSharedVertices(t *testing.T) {
	square := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 0}, {X: 2, Y: 2}, {X: 0, Y: 2}, {X: 0, Y: 0},
	}}}
	triangle := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 2, Y: 2}, {X: 3, Y: 0}, {X: 0, Y: 0},
	}}}
	union, err := square.Union(triangle)
	if err != nil {
		t.Fatalf("multiple shared vertices union: %v", err)
	}
	if union.Kind != "Polygon" || math.Abs(union.Area()-5) > 1e-9 {
		t.Fatalf("union = %#v, want a polygon of area 5", union)
	}
	for _, point := range []Point{{X: 0.5, Y: 0.5}, {X: 2.5, Y: 0.5}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v", point)
		}
	}
}

func TestGeometryUnionSelfTangentRing(t *testing.T) {
	self := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 2, Y: 1},
		{X: 2, Y: 2}, {X: 1, Y: 2}, {X: 1, Y: 1}, {X: 0, Y: 1}, {X: 0, Y: 0},
	}}}
	other := Geometry{Kind: "Polygon", Points: [][]Point{{
		{X: 1.5, Y: 0.5}, {X: 1.5, Y: 2.5}, {X: 3, Y: 2.5}, {X: 3, Y: 0.5}, {X: 1.5, Y: 0.5},
	}}}
	union, err := self.Union(other)
	if err != nil {
		t.Fatalf("self-tangent union: %v", err)
	}
	if union.Kind != "Polygon" || math.Abs(union.Area()-4.5) > 1e-9 {
		t.Fatalf("union = %#v, want a polygon of area 4.5", union)
	}
	ring := union.Points[0]
	for i := 1; i < len(ring); i++ {
		if samePoint(ring[i-1], ring[i]) {
			t.Fatalf("ring has consecutive duplicate at %d: %+v", i, ring)
		}
	}
	for _, point := range []Point{{X: 0.5, Y: 0.5}, {X: 1.5, Y: 0.5}, {X: 2.5, Y: 1}} {
		if !union.Contains(Geometry{Kind: "Point", Points: [][]Point{{point}}}) {
			t.Fatalf("union misses %+v", point)
		}
	}
}

func TestGeometryCollectionUnion(t *testing.T) {
	square := func(minX, minY, maxX, maxY float64) Geometry {
		return Geometry{Kind: "Polygon", Points: [][]Point{{
			{X: minX, Y: minY}, {X: minX, Y: maxY}, {X: maxX, Y: maxY}, {X: maxX, Y: minY}, {X: minX, Y: minY},
		}}}
	}
	multi := Geometry{Kind: "MultiPolygon", Parts: []Geometry{
		square(0, 0, 2, 2),
		square(3, 0, 5, 2),
	}}
	overlapping := Geometry{Kind: "MultiPolygon", Parts: []Geometry{
		square(1, 1, 2.5, 2.5),
		square(4, -1, 6, 1),
	}}
	union, err := multi.Union(overlapping)
	if err != nil {
		t.Fatalf("multipolygon union: %v", err)
	}
	if union.Kind != "MultiPolygon" || len(union.Parts) != 2 {
		t.Fatalf("multipolygon union = %+v", union)
	}
	if math.Abs(union.Area()-12.25) > 1e-9 {
		t.Fatalf("multipolygon area = %v, want 12.25", union.Area())
	}

	collection := Geometry{Kind: "GeometryCollection", Parts: []Geometry{
		square(0, 0, 2, 2),
		square(2, 0, 4, 2),
	}}
	cover := square(1, 1, 3, 3)
	union, err = collection.Union(cover)
	if err != nil {
		t.Fatalf("collection union: %v", err)
	}
	if union.Kind != "Polygon" || math.Abs(union.Area()-10) > 1e-9 {
		t.Fatalf("collection union = %+v area=%v", union, union.Area())
	}

	contained := square(0.5, 0.5, 1.5, 1.5)
	union, err = multi.Union(contained)
	if err != nil || union.Kind != "MultiPolygon" || math.Abs(union.Area()-8) > 1e-9 {
		t.Fatalf("contained union = %+v, %v", union, err)
	}

	disjoint := square(10, 10, 12, 12)
	union, err = multi.Union(disjoint)
	if err != nil || union.Kind != "MultiPolygon" || len(union.Parts) != 3 || math.Abs(union.Area()-12) > 1e-9 {
		t.Fatalf("disjoint union = %+v, %v", union, err)
	}
}
