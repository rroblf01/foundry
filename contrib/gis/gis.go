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

// Raster is a PostGIS raster value backed by the standard PostGIS HEXWKB
// representation. Use RasterField in model tags.
type Raster = postgres.Raster

// RasterBand is one band of a PostGIS raster.
type RasterBand = postgres.RasterBand

// RasterPixelType identifies the pixel storage type of a raster band.
type RasterPixelType = postgres.RasterPixelType

// RasterStatistics summarises valid pixels in a raster band.
type RasterStatistics = postgres.RasterStatistics

// Raster pixel type constants exposed from db/postgres.
const (
	Pixel1BB   = postgres.RasterPixel1BB
	Pixel2BUI  = postgres.RasterPixel2BUI
	Pixel4BUI  = postgres.RasterPixel4BUI
	Pixel8BSI  = postgres.RasterPixel8BSI
	Pixel8BUI  = postgres.RasterPixel8BUI
	Pixel16BSI = postgres.RasterPixel16BSI
	Pixel16BUI = postgres.RasterPixel16BUI
	Pixel32BSI = postgres.RasterPixel32BSI
	Pixel32BUI = postgres.RasterPixel32BUI
	Pixel32BF  = postgres.RasterPixel32BF
	Pixel64BF  = postgres.RasterPixel64BF
	Pixel16BF  = postgres.RasterPixel16BF
)

// NoDataValue returns a pointer suitable for RasterBand.NoData.
func NoDataValue(value float64) *float64 { return postgres.NoDataValue(value) }

// NewRaster builds a PostGIS raster value.
func NewRaster(width, height int, srid int32, bands ...RasterBand) (Raster, error) {
	return postgres.NewRaster(width, height, srid, bands...)
}

// ParseRasterWKB decodes a PostGIS raster WKB payload.
func ParseRasterWKB(data []byte) (Raster, error) { return postgres.ParseRasterWKB(data) }

// ParseRasterHex parses PostGIS raster HEXWKB text.
func ParseRasterHex(text string) (Raster, error) { return postgres.ParseRasterHex(text) }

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

// SpatiaLiteBlob encodes a geometry as a SpatiaLite BLOB-Geometry value.
func SpatiaLiteBlob(geometry Geometry) ([]byte, error) {
	return postgres.SpatiaLiteEncode(geometry)
}

// ParseSpatiaLiteBlob decodes a SpatiaLite BLOB-Geometry value.
func ParseSpatiaLiteBlob(data []byte) (Geometry, error) {
	return postgres.SpatiaLiteDecode(data)
}
