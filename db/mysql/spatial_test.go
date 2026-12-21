package mysql

import (
	"strings"
	"testing"
)

type spatialStub struct {
	wkt  string
	srid int32
}

func (s spatialStub) SQLGeometry() (string, int32) { return s.wkt, s.srid }

func TestMySQLGeometryQuoteValue(t *testing.T) {
	got := quoteValue(spatialStub{wkt: "POINT(1 2)", srid: 4326})
	if got != "ST_GeomFromText('POINT(1 2)', 4326)" {
		t.Fatalf("geometry quote = %q", got)
	}
	got = quoteValue(spatialStub{wkt: "POINT(3 4)"})
	if got != "ST_GeomFromText('POINT(3 4)')" {
		t.Fatalf("geometry without SRID quote = %q", got)
	}
	if interpolated := interpolate("INSERT INTO places (geom) VALUES (?)", spatialStub{wkt: "POINT(1 2)", srid: 4326}); !strings.Contains(interpolated, "ST_GeomFromText('POINT(1 2)', 4326)") {
		t.Fatalf("interpolated = %q", interpolated)
	}
}
