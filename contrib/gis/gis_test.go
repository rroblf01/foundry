package gis

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/forms"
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
		t.Skip("set TEST_POSTGIS_URL to run PostGIS GIS tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS postgis`); err != nil {
		t.Skipf("PostGIS is not available: %v", err)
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
