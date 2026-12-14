// Package gis provides high-level GIS field helpers over Foundry's PostGIS
// geometry support, the counterpart of django.contrib.gis.
package gis

import (
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/orm"
)

// Geometry is a PostGIS geometry value. Use PointField or GeometryField in
// model tags.
type Geometry = postgres.Geometry

// Point is a coordinate pair (with optional Z/M).
type Point = postgres.Point

// Distance is accepted by geometry distance lookups.
type Distance = orm.Distance

// PointAt builds a Point geometry with the given SRID.
func PointAt(x, y float64, srid int32) Geometry {
	return Geometry{Kind: "Point", SRID: srid, Points: [][]Point{{{X: x, Y: y}}}}
}

// LineString builds a line from points.
func LineString(points []Point, srid int32) Geometry {
	return Geometry{Kind: "LineString", SRID: srid, Points: [][]Point{append([]Point(nil), points...)}}
}

// Polygon builds a polygon from one or more rings; each ring is closed if the
// caller does not close it automatically.
func Polygon(rings [][]Point, srid int32) Geometry {
	copied := make([][]Point, len(rings))
	for i, ring := range rings {
		points := append([]Point(nil), ring...)
		if len(points) > 0 && points[0] != points[len(points)-1] {
			points = append(points, points[0])
		}
		copied[i] = points
	}
	return Geometry{Kind: "Polygon", SRID: srid, Points: copied}
}

// ParseWKT parses EWKT/WKT or EWKB hex.
func ParseWKT(text string) (Geometry, error) {
	return postgres.ParseWKT(text)
}
