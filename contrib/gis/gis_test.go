package gis

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

type geoPlace struct {
	orm.Model
	Name     string   `foundry:"CharField,max_length=100"`
	Location Geometry `foundry:"PointField,srid=4326"`
	Area     Geometry `foundry:"GeometryField,srid=4326"`
}

func (geoPlace) Meta() orm.Meta { return orm.Meta{TableName: "gis_places", Ordering: []string{"ID"}} }

func init() { _ = orm.TryRegister[geoPlace]() }

type geoRaster struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
	DEM  Raster `foundry:"RasterField,srid=4326"`
}

func (geoRaster) Meta() orm.Meta { return orm.Meta{TableName: "gis_rasters", Ordering: []string{"ID"}} }

func init() { _ = orm.TryRegister[geoRaster]() }

func TestGeometryConstructorsAndParsing(t *testing.T) {
	point := PointAt(1, 2, 4326)
	if point.Kind != "Point" || point.Points[0][0].X != 1 || point.SRID != 4326 {
		t.Fatalf("point = %+v", point)
	}
	text, err := point.MarshalText()
	if err != nil || string(text) != "SRID=4326;POINT(1 2)" {
		t.Fatalf("marshal = %q, %v", text, err)
	}
	parsed, err := ParseWKT(string(text))
	if err != nil || parsed.Kind != "Point" || parsed.Points[0][0].Y != 2 || parsed.SRID != 4326 {
		t.Fatalf("parsed = %+v, %v", parsed, err)
	}
	polygon := Polygon([][]Point{{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}}}, 4326)
	if polygon.Kind != "Polygon" || len(polygon.Points) != 1 || len(polygon.Points[0]) != 5 {
		t.Fatalf("polygon = %+v", polygon)
	}
	line := LineString([]Point{{X: 0, Y: 0}, {X: 1, Y: 1}}, 4326)
	if line.Kind != "LineString" || len(line.Points[0]) != 2 {
		t.Fatalf("line = %+v", line)
	}
	if _, err := ParseWKT("CIRCLE(0 0, 1)"); err == nil {
		t.Fatal("unsupported WKT accepted")
	}
}

func TestSchemaAndFormsRegistration(t *testing.T) {
	schema, err := orm.SchemaFor[geoPlace]()
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, field := range schema.Fields {
		types[field.Name] = field.SQLType
	}
	if types["Location"] != "geometry(Point,4326)" || types["Area"] != "geometry(Geometry,4326)" {
		t.Fatalf("types = %+v", types)
	}
	form, err := forms.NewModelForm[geoPlace]()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, field := range form.Fields() {
		if field.Name == "Location" {
			found = true
		}
	}
	if !found {
		t.Fatal("geometry field missing from ModelForm")
	}
	site := admin.NewSite("GIS")
	if err := admin.RegisterOn[geoPlace](site, admin.Options{
		ListDisplay: []string{"Name", "Location"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := site.Lookup("gis", "geoplace"); !ok {
		t.Fatal("GIS model not registered in admin")
	}
}

func TestPostGISFieldsAndLookups(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGIS_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_POSTGIS_URL", "set TEST_POSTGIS_URL to run PostGIS GIS tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS postgis`); err != nil {
		testenv.Skip(t, "TEST_POSTGIS_URL", "PostGIS is not available: %v", err)
	}
	restore := orm.SetDatabase(pool)
	defer restore()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS gis_places`); err != nil {
		t.Fatal(err)
	}
	schema, err := orm.SchemaFor[geoPlace]()
	if err != nil {
		t.Fatal(err)
	}
	operations := migrations.Detect([]orm.SchemaModel{schema}, migrations.NewState())
	migration := &migrations.Migration{App: fmt.Sprintf("gis_%d", time.Now().UnixNano()), Name: "0001_initial", Operations: operations}
	if _, err := migrations.Apply(ctx, pool, []*migrations.Migration{migration}); err != nil {
		t.Fatal(err)
	}
	square := Polygon([][]Point{{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}}}, 4326)
	places := []*geoPlace{
		{Name: "inside", Location: PointAt(1, 1, 4326), Area: square},
		{Name: "far", Location: PointAt(10, 10, 4326), Area: Polygon([][]Point{{{X: 8, Y: 8}, {X: 8, Y: 9}, {X: 9, Y: 9}, {X: 9, Y: 8}}}, 4326)},
	}
	for _, place := range places {
		if err := orm.Create(ctx, place); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := orm.Objects[geoPlace]().Filter("Name", "inside").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Location.Kind != "Point" || loaded.Location.Points[0][0].X != 1 || loaded.Location.SRID != 4326 {
		t.Fatalf("location = %+v", loaded.Location)
	}
	inside := PointAt(2, 2, 4326)
	count, err := orm.Objects[geoPlace]().Filter("Location__within", square).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("within = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Area__contains", inside).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("contains = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Area__intersects", inside).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("intersects = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Area__touches", Polygon([][]Point{{{X: 4, Y: 0}, {X: 4, Y: 4}, {X: 5, Y: 4}, {X: 5, Y: 0}}}, 4326)).Count(ctx)
	if err != nil || count < 0 {
		t.Fatalf("touches = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Location__distance_lte", orm.Distance{Geometry: PointAt(1, 1, 4326), Value: 0.5}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("distance_lte = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Location__dwithin", orm.Distance{Geometry: PointAt(1, 1, 4326), Value: 0.5}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("dwithin = %d, %v", count, err)
	}
	form, err := forms.NewModelForm[geoPlace]()
	if err != nil {
		t.Fatal(err)
	}
	form.Bind(map[string][]string{"Name": {"form"}, "Location": {"SRID=4326;POINT(3 3)"}, "Area": {"SRID=4326;POLYGON((0 0,0 2,2 2,2 0,0 0))"}})
	if !form.IsValid() {
		t.Fatalf("form errors = %+v", form.Errors())
	}
	created := &geoPlace{}
	if err := form.Save(ctx, created); err != nil {
		t.Fatal(err)
	}
	if created.Location.Kind != "Point" || created.Location.Points[0][0].X != 3 {
		t.Fatalf("form location = %+v", created.Location)
	}
}

func TestRasterFieldSchemaFormsAdminAndSQLiteFallback(t *testing.T) {
	schema, err := orm.SchemaFor[geoRaster]()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, field := range schema.Fields {
		if field.Name == "DEM" {
			found = true
			if field.Type != "RasterField" || field.SQLType != "raster" {
				t.Fatalf("raster schema field = %+v", field)
			}
		}
	}
	if !found {
		t.Fatal("raster schema field missing")
	}
	form, err := forms.NewModelForm[geoRaster]()
	if err != nil {
		t.Fatal(err)
	}
	formFieldFound := false
	for _, field := range form.Fields() {
		if field.Name == "DEM" {
			formFieldFound = true
		}
	}
	if !formFieldFound {
		t.Fatal("raster field missing from ModelForm")
	}
	site := admin.NewSite("Raster")
	if err := admin.RegisterOn[geoRaster](site, admin.Options{ListDisplay: []string{"Name", "DEM"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := site.Lookup("gis", "georaster"); !ok {
		t.Fatal("raster model not registered in admin")
	}

	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "gis-raster.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE gis_rasters (id INTEGER PRIMARY KEY, name TEXT NOT NULL, dem TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	dem, err := NewRaster(2, 2, 4326,
		RasterBand{PixelType: Pixel8BUI, NoData: NoDataValue(255), Values: []float64{1, 2, 3, 255}},
		RasterBand{PixelType: Pixel32BF, Values: []float64{10, 20, 30, 40}},
	)
	if err != nil {
		t.Fatal(err)
	}
	dem.ScaleX, dem.ScaleY = 30, -30
	dem.IPX, dem.IPY = -180, 90
	record := &geoRaster{Name: "elevation", DEM: dem}
	if err := orm.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[geoRaster]().Get(ctx, "ID", record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DEM.SRID != 4326 || loaded.DEM.Width != 2 || len(loaded.DEM.Bands) != 2 {
		t.Fatalf("loaded raster = %+v", loaded.DEM)
	}
	if value, err := loaded.DEM.At(0, 1, 0); err != nil || value != 2 {
		t.Fatalf("loaded pixel = %g, %v", value, err)
	}
	if value, err := loaded.DEM.At(1, 1, 1); err != nil || value != 40 {
		t.Fatalf("loaded float pixel = %g, %v", value, err)
	}
	stats, err := loaded.DEM.Statistics(0)
	if err != nil || stats.Count != 3 || stats.NoData != 1 || stats.Mean != 2 {
		t.Fatalf("raster stats = %+v, %v", stats, err)
	}
	// Exact lookup serializes the raster to HEXWKB on SQLite too.
	filtered, err := orm.Objects[geoRaster]().Filter("DEM", loaded.DEM).All(ctx)
	if err != nil || len(filtered) != 1 || filtered[0].Name != "elevation" {
		t.Fatalf("raster filter = %+v, %v", filtered, err)
	}
	// Editing the raster persists the updated pixel and geotransform.
	loaded.DEM.ScaleX = 60
	loaded.DEM.SetValue(0, 0, 0, 9)
	if err := orm.Save(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if err := loaded.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if loaded.DEM.ScaleX != 60 {
		t.Fatalf("updated geotransform = %g", loaded.DEM.ScaleX)
	}
	if value, _ := loaded.DEM.At(0, 0, 0); value != 9 {
		t.Fatalf("updated pixel = %g", value)
	}
	// ModelForm accepts HEXWKB input and saves through the same ORM field.
	hexText, err := loaded.DEM.HexWKB()
	if err != nil {
		t.Fatal(err)
	}
	editForm, err := forms.NewModelForm[geoRaster]()
	if err != nil {
		t.Fatal(err)
	}
	editForm.Bind(map[string][]string{"Name": {"form-raster"}, "DEM": {hexText}})
	if !editForm.IsValid() {
		t.Fatalf("raster form errors = %+v", editForm.Errors())
	}
	created := &geoRaster{}
	if err := editForm.Save(ctx, created); err != nil {
		t.Fatal(err)
	}
	if created.DEM.Width != 2 || created.DEM.SRID != 4326 {
		t.Fatalf("form saved raster = %+v", created.DEM)
	}
	minX, minY, maxX, maxY, ok := created.DEM.Bounds()
	if !ok || minX != -180 || maxY != 90 || minY != maxY-60 || maxX != minX+120 {
		t.Fatalf("raster bounds = %g,%g,%g,%g %v", minX, minY, maxX, maxY, ok)
	}
}

func TestSpatiaLiteBlobAndSQLiteSpatialORM(t *testing.T) {
	point := ParseWKTMust(t, "SRID=4326;POINT(1 1)")
	blob, err := SpatiaLiteBlob(point)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ParseSpatiaLiteBlob(blob)
	if err != nil || decoded.Kind != "Point" || decoded.SRID != 4326 {
		t.Fatalf("SpatiaLite roundtrip = %+v, %v", decoded, err)
	}
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "gis-spatialite.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE gis_places (id INTEGER PRIMARY KEY, name TEXT NOT NULL, location BLOB NOT NULL, area BLOB NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	square := Polygon([][]Point{{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}}}, 4326)
	inside := &geoPlace{Name: "inside", Location: PointAt(1, 1, 4326), Area: square}
	outside := &geoPlace{Name: "outside", Location: PointAt(10, 10, 4326), Area: Polygon([][]Point{{{X: 8, Y: 8}, {X: 8, Y: 9}, {X: 9, Y: 9}, {X: 9, Y: 8}}}, 4326)}
	for _, place := range []*geoPlace{inside, outside} {
		if err := orm.Create(ctx, place); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := orm.Objects[geoPlace]().Filter("Name", "inside").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Location.Kind != "Point" || loaded.Location.Points[0][0].X != 1 || loaded.Location.SRID != 4326 {
		t.Fatalf("loaded SQLite geometry = %+v", loaded.Location)
	}
	// Raw SQL exposes the SpatiaLite BLOB as text through AsText.
	rows, err := connection.Query(ctx, `SELECT AsText(location), ST_SRID(location) FROM gis_places WHERE name = 'inside'`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("raw geometry row missing")
	}
	var text string
	var srid int64
	if err := rows.Scan(&text, &srid); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if !strings.Contains(text, "POINT(1 1)") || srid != 4326 {
		t.Fatalf("raw geometry = %q, %d", text, srid)
	}
	// ORM spatial lookups run through the built-in SQLite SpatiaLite functions.
	count, err := orm.Objects[geoPlace]().Filter("Location__within", square).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("SQLite within = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Area__contains", PointAt(1, 1, 4326)).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("SQLite contains = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Area__intersects", PointAt(8.5, 8.5, 4326)).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("SQLite intersects = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Location__distance_lte", orm.Distance{Geometry: PointAt(1, 1, 4326), Value: 0.5}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("SQLite distance_lte = %d, %v", count, err)
	}
	count, err = orm.Objects[geoPlace]().Filter("Location__dwithin", orm.Distance{Geometry: PointAt(1, 1, 4326), Value: 0.5}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("SQLite dwithin = %d, %v", count, err)
	}
}

func ParseWKTMust(t *testing.T, text string) Geometry {
	t.Helper()
	geometry, err := ParseWKT(text)
	if err != nil {
		t.Fatal(err)
	}
	return geometry
}
